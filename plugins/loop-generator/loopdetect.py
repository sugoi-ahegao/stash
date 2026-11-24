"""Loop detector v2, ported from the featured-loops prototype (branch archive/featured-loops,
prototypes/loop-detect/loopdetect.py; settings and reasoning in its LEARNINGS.md).

Finds loopable, rhythmic moments in a video and cuts short hard-cut loops. One ffmpeg pass
over a 160x90 gray 15 fps stream (+ 4 kHz mono audio) gives shot cuts, motion, camera
motion, rhythm (periodicity of the top temporal PCA components), loudness and exposure.
5 s windows are scored, the best few per part of the scene go to NudeNet for
explicitness, and a 3-6 s loop with matching start/end frames is cut for each.

Changes from the prototype:
  - ffmpeg/ffprobe paths come from Stash; nothing assumes Linux (paths, filters, shells)
  - GPU: NudeNet on onnxruntime's CUDA provider, NVENC for the clips. Analysis decode is on the CPU
    by default (NVDEC, <codec>_cuvid, is an option: ~2x slower here). Each GPU step falls
    back to the CPU and says so
  - loop points are found for every NudeNet candidate and stored; clip files are cut only
    for the few that will be rated (clips_per_scene: the picks plus near-misses/rejects)
  - no crossfades (hard cuts only), no recut/rescore CLI
"""
import hashlib
import json
import math
import os
import subprocess
import sys

os.environ.setdefault("OPENBLAS_NUM_THREADS", "1")  # tiny matrices: BLAS thread spin-up costs more than it saves
os.environ.setdefault("OMP_NUM_THREADS", "1")
import numpy as np  # noqa: E402

AFPS = 15            # analysis fps
W, H = 160, 90       # analysis size
AR = 4000            # audio sample rate
WIN = 5.0            # window seconds
STEP = 1.0
MIN_SEP = 30.0       # floor; v2 uses max(MIN_SEP, duration / 14)
TOP_N = 6            # up to 6 loops per scene (fewer when candidates fall below MIN_FINAL)
SEGMENTS = 6         # candidates and picks are spread over this many equal parts of the scene
CANDS_PER_SEG = 6
LOOP_MIN, LOOP_MAX = 3.0, 6.0
OUT_H = 720

# ---- v2 tuning (2026-11-14) ----
RHYTHM_GATE = 0.40
RHYTHM_SAT = 0.60
LUMA_OK, LUMA_DARK = 100.0, 35.0
FACE_BASE = 0.85
EXPL_MAX = 0.75
GRAPHIC_MAX = 0.15
MIN_FINAL = 0.30
INTENSITY_LO, INTENSITY_HI = 0.20, 0.40
INTENSITY_FALLOFF = 0.20
INTENSITY_FLOOR = 0.40
EXPL_TARGET_LO, EXPL_TARGET_HI = 0.25, 0.70
EXPL_FALLOFF = 0.20
EXPL_FLOOR = 0.20
EXPL_CONF = 0.35
GRAPHIC_AREA_DOMINANT = 0.12
NUDENET_CANDIDATES = SEGMENTS * CANDS_PER_SEG
NUDENET_FRAMES = 3
NUDENET_SEP = 6.0

# NudeNet gets at most this much GPU memory: other apps hold ~4 GB of the 8 GB card
NUDENET_GPU_MEM = 1536 * 1024 * 1024

NO_WINDOW = getattr(subprocess, "CREATE_NO_WINDOW", 0)  # no console flashes on Windows


class Tools:
    """ffmpeg/ffprobe to use and what ran on the GPU."""

    def __init__(self, ffmpeg="ffmpeg", ffprobe="ffprobe", log=None, gpu_decode=False):
        self.gpu_decode = gpu_decode  # NVDEC is opt-in: measured ~2x slower than CPU decode for this pass
        self.ffmpeg = ffmpeg
        self.ffprobe = ffprobe
        self.log = log or (lambda level, msg: print(msg, file=sys.stderr))
        self.gpu = {"decode": None, "nudenet": None, "encode": None}  # "gpu" / "cpu" once known
        self.warnings = []
        self._decoders = None
        self._nvenc = None

    def warn_cpu(self, step, why):
        msg = f"GPU not used for {step}: {why}. Running on the CPU."
        if msg not in self.warnings:
            self.warnings.append(msg)
            self.log("warning", msg)

    def run(self, args, **kw):
        return subprocess.run(args, creationflags=NO_WINDOW, **kw)

    def cuvid_decoder(self, codec):
        if self._decoders is None:
            out = self.run([self.ffmpeg, "-hide_banner", "-decoders"], stdout=subprocess.PIPE,
                           stderr=subprocess.DEVNULL).stdout.decode(errors="replace")
            self._decoders = {ln.split()[1] for ln in out.splitlines() if "_cuvid" in ln and len(ln.split()) > 1}
        name = f"{codec}_cuvid"
        return name if name in self._decoders else None

    def has_nvenc(self):
        if self._nvenc is None:
            # an actual 1-frame encode: listing the encoder doesn't mean a GPU is there
            r = self.run([self.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=black:s=256x144:d=0.1",
                          "-frames:v", "1", "-c:v", "h264_nvenc", "-f", "null", "-"],
                         stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
            self._nvenc = r.returncode == 0
            if not self._nvenc:
                self.warn_cpu("encoding clips (NVENC)", r.stderr.decode(errors="replace").strip()[-200:] or "unavailable")
        return self._nvenc


def run_analysis_decode(tools, path, codec, tmpdir):
    """Gray 160x90 frames at AFPS, scdet scores per frame, mono audio. NVDEC first."""
    dec = tools.cuvid_decoder(codec) if codec and tools.gpu_decode else None
    if dec:
        try:
            out = _analysis_decode(tools, path, tmpdir, ["-c:v", dec, "-resize", f"{W}x{H}"], scale="")
            tools.gpu["decode"] = "gpu"
            return out
        except Exception as ex:  # unsupported profile/bit depth, no device, ...
            tools.warn_cpu("decoding (NVDEC)", str(ex)[-200:])
    elif tools.gpu_decode:
        tools.warn_cpu("decoding (NVDEC)", f"no NVDEC decoder for codec {codec!r} in this ffmpeg")
    # "cpu-default" is the choice, not a fallback: the page only warns about "cpu"
    tools.gpu["decode"] = "cpu" if tools.gpu_decode else "cpu-default"
    return _analysis_decode(tools, path, tmpdir, [], scale=f"scale={W}:{H}:flags=area,")


def _analysis_decode(tools, path, tmpdir, dec_args, scale):
    # the scdet metadata file is named relative to cwd: a Windows path's "C:" would break the filter
    vf = (f"fps={AFPS},{scale}format=gray,"
          "scdet=t=100,metadata=mode=print:key=lavfi.scd.score:file=scd.txt")
    cmd = [tools.ffmpeg, "-nostdin", "-v", "error"] + dec_args + ["-i", path,
           "-map", "0:v:0", "-vf", vf, "-f", "rawvideo", "pipe:1",
           "-map", "0:a:0?", "-ac", "1", "-ar", str(AR), "-f", "s16le", "-y", "audio.raw"]
    for f in ("scd.txt", "audio.raw"):
        try:
            os.remove(os.path.join(tmpdir, f))
        except OSError:
            pass
    p = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, cwd=tmpdir, creationflags=NO_WINDOW)
    raw, err = p.communicate()
    if p.returncode != 0 or len(raw) < W * H * AFPS:
        raise RuntimeError(f"ffmpeg decode failed ({p.returncode}): {err.decode(errors='replace').strip()[-300:]}")
    frames = np.frombuffer(raw, np.uint8)[: (len(raw) // (W * H)) * W * H].reshape(-1, H, W)
    scores = np.zeros(len(frames), np.float32)
    i = -1
    scd_file = os.path.join(tmpdir, "scd.txt")
    if os.path.exists(scd_file):
        with open(scd_file) as fh:
            for line in fh:
                if line.startswith("frame:"):
                    i += 1
                elif line.startswith("lavfi.scd.score=") and 0 <= i < len(scores):
                    scores[i] = float(line.split("=", 1)[1])
    aud_file = os.path.join(tmpdir, "audio.raw")
    audio = np.fromfile(aud_file, np.int16).astype(np.float32) / 32768.0 if os.path.exists(aud_file) else np.zeros(0, np.float32)
    return frames, scores, audio


def phase_shift(a_f, b_f):
    """Global translation between two frames from precomputed FFTs; returns (dx, dy, peak)."""
    r = a_f * np.conj(b_f)
    r /= np.abs(r) + 1e-6
    c = np.fft.ifft2(r).real
    idx = np.argmax(c)
    dy, dx = np.unravel_index(idx, c.shape)
    if dy > H // 2:
        dy -= H
    if dx > W // 2:
        dx -= W
    return dx, dy, c.flat[idx]


def per_frame_features(frames):
    n = len(frames)
    f = frames.astype(np.float32)
    cy0, cy1, cx0, cx1 = H // 4, 3 * H // 4, W // 4, 3 * W // 4
    border = np.ones((H, W), bool)
    border[cy0:cy1, cx0:cx1] = False
    centre_m = np.zeros(n, np.float32)
    border_m = np.zeros(n, np.float32)
    shift = np.zeros(n, np.float32)
    luma = f.mean(axis=(1, 2))
    win2d = np.outer(np.hanning(H), np.hanning(W)).astype(np.float32)
    prev_fft = None
    for t in range(n):
        cur_fft = np.fft.fft2(f[t] * win2d)
        if t > 0:
            d = np.abs(f[t] - f[t - 1])
            centre_m[t] = d[cy0:cy1, cx0:cx1].mean()
            border_m[t] = d[border].mean()
            dx, dy, _ = phase_shift(cur_fft, prev_fft)
            shift[t] = math.hypot(dx, dy)
        prev_fft = cur_fft
    return centre_m, border_m, shift, luma


def shot_bounds(scd, centre_m, border_m):
    """Cut where scdet score is high, or full-frame diff spikes far above its neighbourhood."""
    full = (centre_m + border_m) / 2
    n = len(scd)
    cuts = [0]
    for t in range(1, n):
        lo, hi = max(0, t - 8), min(n, t + 9)
        neigh = np.median(full[lo:hi])
        if scd[t] > 12 or (full[t] > 25 and full[t] > 4 * (neigh + 1)):
            if t - cuts[-1] > 3:
                cuts.append(t)
    cuts.append(n)
    shot_id = np.zeros(n, np.int32)
    for k in range(len(cuts) - 1):
        shot_id[cuts[k]:cuts[k + 1]] = k
    return cuts, shot_id


def periodicity(sig, fps=AFPS, fmin=0.7, fmax=3.5):
    """Max normalised autocorrelation at a local peak with lag in [fps/fmax, fps/fmin]. Returns (score, hz)."""
    x = sig - np.convolve(sig, np.ones(9) / 9, mode="same")
    x = sig - sig.mean() if len(sig) < 20 else x
    x = x - x.mean()
    den = (x * x).sum()
    if den <= 1e-9:
        return 0.0, 0.0
    lmin, lmax = max(2, int(math.floor(fps / fmax))), int(math.ceil(fps / fmin))
    ac = np.array([(x[:-lag] * x[lag:]).sum() / den * len(x) / (len(x) - lag) for lag in range(1, lmax + 2)])
    best, best_l = 0.0, 0
    for lag in range(lmin, lmax + 1):
        i = lag - 1
        if ac[i] >= ac[i - 1] and ac[i] >= ac[i + 1] and ac[i] > best:
            best, best_l = ac[i], lag
    return float(max(0.0, best)), (fps / best_l if best_l else 0.0)


def window_rhythm(frames, a, b):
    """Periodicity of the top PCA components of the centre crop over frames[a:b]."""
    crop = frames[a:b, H // 6:5 * H // 6, W // 6:5 * W // 6:2][:, ::2, :].astype(np.float32)
    X = crop.reshape(len(crop), -1)
    X = X - X.mean(axis=0)
    try:
        ev, V = np.linalg.eigh(X @ X.T)
    except np.linalg.LinAlgError:
        return 0.0, 0.0
    order = np.argsort(ev)[::-1]
    S = np.sqrt(np.clip(ev[order], 0, None))
    U = V[:, order]
    best, hz = 0.0, 0.0
    tot = (S ** 2).sum() + 1e-9
    for k in range(min(3, len(S))):
        p, f = periodicity(U[:, k] * S[k])
        w = min(1.0, 3 * S[k] ** 2 / tot)
        if p * w > best:
            best, hz = p * w, f
    return best, hz


def score_windows(frames, centre_m, border_m, shift, luma, shot_id, audio, duration):
    n = len(frames)
    wn = int(WIN * AFPS)
    st = int(STEP * AFPS)
    lo_t, hi_t = 0.05 * duration, 0.95 * duration
    spf = AR // AFPS
    if len(audio) >= spf:
        na = len(audio) // spf
        arms = np.sqrt((audio[: na * spf].reshape(na, spf) ** 2).mean(axis=1) + 1e-12)
        arms = np.pad(arms, (0, max(0, n - na)))[:n]
    else:
        arms = np.zeros(n, np.float32)
    adb = 20 * np.log10(arms + 1e-6)
    a_ref = np.percentile(adb[int(n * .05):int(n * .95)], [10, 90]) if n > 100 else np.array([-60, -20])
    m_ref = np.percentile(centre_m[int(n * .05):int(n * .95)], 90) + 1e-3 if n > 100 else 1.0
    out = []
    for a in range(0, n - wn, st):
        b = a + wn
        t0 = a / AFPS
        if t0 < lo_t or b / AFPS > hi_t:
            continue
        if shot_id[a] != shot_id[b - 1]:
            continue
        cm = centre_m[a + 1:b]
        bm = border_m[a + 1:b]
        sh = shift[a + 1:b]
        level = float(np.median(cm))
        if level < 0.5:
            continue
        lvl = min(1.0, level / m_ref)
        blocks = cm[: (len(cm) // AFPS) * AFPS].reshape(-1, AFPS).mean(axis=1)
        sustain = float((blocks > 0.4 * level).mean())
        rhythm, hz = window_rhythm(frames, a, b)
        rhythm_m, _ = periodicity(cm, fmax=5.0)
        g = float(np.median(sh))
        gmean = float(sh.mean())
        steady = math.exp(-0.6 * g) * math.exp(-0.15 * max(0.0, gmean - g))
        cb = float(np.median(cm) / (np.median(bm) + 0.3))
        centred = min(1.0, 0.6 + 0.4 * (cb - 0.8)) if cb > 0.8 else 0.6 * cb / 0.8
        centred = max(0.3, centred)
        y = float(luma[a:b].mean())
        expo = 1.0 if 45 <= y <= 205 else max(0.2, 1 - abs(y - (45 if y < 45 else 205)) / 40)
        wa = adb[a:b]
        aud = float(np.clip((np.median(wa) - a_ref[0]) / (a_ref[1] - a_ref[0] + 1e-6), 0, 1))
        aud_sus = float(np.clip(1 - np.std(wa) / 12, 0, 1))
        audio_bonus = 0.1 * aud * aud_sus
        rh = max(rhythm, 0.6 * rhythm_m)
        rate = hz if hz else 1.5
        intensity = 0.6 * lvl + 0.4 * float(np.clip((rate - 0.7) / 2.3, 0, 1))
        motion_base = (rh ** 1.5) * (0.5 + 0.5 * sustain) * steady * centred * expo
        out.append(dict(t0=round(t0, 2), t1=round(b / AFPS, 2), a=a, b=b,
                        motion_base=round(motion_base, 4), audio_bonus=round(audio_bonus, 4),
                        rhythm=round(rhythm, 3), rhythm_hz=round(hz, 2), rhythm_motion=round(rhythm_m, 3),
                        motion=round(level, 2), motion_rel=round(lvl, 3), intensity=round(intensity, 3), sustain=round(sustain, 2),
                        cam_shift=round(g, 2), steady=round(steady, 3), centre_ratio=round(cb, 2),
                        centred=round(centred, 3), luma=round(y, 1), exposure=round(expo, 2),
                        audio=round(aud, 2), audio_sustain=round(aud_sus, 2), shot=int(shot_id[a])))
    for w in out:
        apply_bands(w)
    return out


def apply_bands(w):
    ib = band(w["intensity"], INTENSITY_LO, INTENSITY_HI, INTENSITY_FALLOFF, INTENSITY_FLOOR)
    w["intensity_band"] = round(ib, 3)
    rh = max(w["rhythm"], 0.6 * w["rhythm_motion"])
    gate = 1.0 if rh >= RHYTHM_GATE else 0.0
    rhs = 0.6 + 0.4 * min(1.0, rh / RHYTHM_SAT)
    y = w["luma"]
    dark = 1.0 if y >= LUMA_OK else max(0.2, 0.35 + 0.65 * (y - LUMA_DARK) / (LUMA_OK - LUMA_DARK))
    w["dark_factor"] = round(dark, 3)
    w["score"] = round(gate * rhs * (0.7 + 0.3 * w["sustain"]) * math.sqrt(w["steady"])
                       * (0.7 + 0.3 * w["centred"]) * dark * ib, 4)
    if "explicitness" in w:
        eb = band(w["explicitness"], EXPL_TARGET_LO, EXPL_TARGET_HI, EXPL_FALLOFF, EXPL_FLOOR)
        w["expl_band"] = round(eb, 3)
        over = w["explicitness"] > EXPL_MAX or w.get("graphic_area", 0) > GRAPHIC_MAX
        w["rejected"] = "explicitness ceiling" if over else None
        f = 0.0 if over else w["score"] * eb * (FACE_BASE + (1 - FACE_BASE) * w["face_frac"])
        w["final"] = round(f, 4)
        w["in_sweet_spot"] = bool(ib == 1.0 and eb == 1.0)


def band(x, lo, hi, falloff, floor):
    if lo <= x <= hi:
        return 1.0
    d = lo - x if x < lo else x - hi
    return max(floor, 1.0 - (1.0 - floor) * d / falloff)


SUGGESTIVE = {"FEMALE_BREAST_COVERED": 0.25, "BUTTOCKS_COVERED": 0.25, "FEMALE_GENITALIA_COVERED": 0.3,
              "BELLY_EXPOSED": 0.15, "ARMPITS_EXPOSED": 0.1, "FEET_EXPOSED": 0.05, "MALE_BREAST_EXPOSED": 0.1,
              "FEMALE_BREAST_EXPOSED": 0.5, "BUTTOCKS_EXPOSED": 0.5}
GRAPHIC = {"FEMALE_GENITALIA_EXPOSED", "MALE_GENITALIA_EXPOSED", "ANUS_EXPOSED"}


def frame_explicitness(dets, area):
    e, face, graphic_frac = 0.0, False, 0.0
    for d in dets:
        if d["score"] < EXPL_CONF:
            continue
        c = d["class"]
        if c == "FACE_FEMALE":
            face = True
        elif c in SUGGESTIVE:
            e = max(e, SUGGESTIVE[c])
        elif c in GRAPHIC:
            frac = d["box"][2] * d["box"][3] / area
            graphic_frac = max(graphic_frac, frac)
            e = max(e, 0.7 + 0.3 * min(1.0, frac / GRAPHIC_AREA_DOMINANT))
    return e, face, graphic_frac


_DETECTOR = None


def detector(tools):
    """NudeNet on onnxruntime's CUDA provider when it works, else the CPU (with a warning).
    NudeDetector ignores its providers argument, so the session is replaced here."""
    global _DETECTOR
    if _DETECTOR is not None:
        return _DETECTOR
    import onnxruntime as ort
    from nudenet import NudeDetector
    det = NudeDetector()
    model = os.path.join(os.path.dirname(sys.modules["nudenet"].__file__), "320n.onnx")
    try:
        if hasattr(ort, "preload_dlls"):
            ort.preload_dlls()  # CUDA/cuDNN from the pip nvidia-* wheels
    except Exception as ex:
        tools.log("debug", f"onnxruntime.preload_dlls: {ex}")
    if "CUDAExecutionProvider" in ort.get_available_providers():
        try:
            sess = ort.InferenceSession(model, providers=[
                ("CUDAExecutionProvider", {"gpu_mem_limit": NUDENET_GPU_MEM, "arena_extend_strategy": "kSameAsRequested"}),
                "CPUExecutionProvider"])
            if sess.get_providers()[0] == "CUDAExecutionProvider":
                det.onnx_session = sess
                tools.gpu["nudenet"] = "gpu"
            else:
                tools.warn_cpu("NudeNet", "the CUDA provider did not load (check CUDA 13 / cuDNN 9, see README)")
        except Exception as ex:
            tools.warn_cpu("NudeNet", str(ex)[-200:])
    else:
        tools.warn_cpu("NudeNet", "onnxruntime has no CUDA provider (install onnxruntime-gpu, see README)")
    if tools.gpu["nudenet"] is None:
        det.onnx_session = ort.InferenceSession(model, providers=["CPUExecutionProvider"])
        tools.gpu["nudenet"] = "cpu"
    _DETECTOR = det
    return det


def nudenet_score(tools, path, windows):
    """Run NudeNet on a few frames of each candidate window; adds explicitness fields in place."""
    det = detector(tools)
    for w in windows:
        es, faces, gf, classes = [], 0, 0.0, {}
        for k in range(NUDENET_FRAMES):
            t = w["t0"] + (k + 0.5) * (w["t1"] - w["t0"]) / NUDENET_FRAMES
            cmd = [tools.ffmpeg, "-nostdin", "-v", "error", "-ss", f"{t:.3f}", "-i", path, "-frames:v", "1",
                   "-vf", "scale=640:360", "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1"]
            raw = tools.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL).stdout
            if len(raw) != 640 * 360 * 4:
                continue
            # NudeNet converts its input with cv2.COLOR_RGBA2BGR, so it wants RGBA
            img = np.frombuffer(raw, np.uint8).reshape(360, 640, 4).copy()
            dets = det.detect(img)
            e, face, g = frame_explicitness(dets, 640 * 360)
            es.append(e)
            faces += face
            gf = max(gf, g)
            for d in dets:
                if d["score"] >= EXPL_CONF:
                    classes[d["class"]] = classes.get(d["class"], 0) + 1
        ex = float(0.6 * np.mean(es) + 0.4 * np.max(es)) if es else 0.0
        w["explicitness"] = round(ex, 3)
        w["face_frac"] = round(faces / max(1, len(es)), 2)
        w["graphic_area"] = round(gf, 3)
        w["nudenet_classes"] = classes
        apply_bands(w)


def segment_of(w, duration):
    lo, hi = 0.05 * duration, 0.95 * duration
    return min(SEGMENTS - 1, max(0, int((w["t0"] - lo) / (hi - lo) * SEGMENTS)))


def candidates(windows, sep, duration):
    """Top windows by score, at least `sep` s apart, CANDS_PER_SEG from each part of the scene."""
    ranked = [w for w in sorted(windows, key=lambda w: -w["score"]) if w["score"] > 0]
    out, per = [], {}
    for w in ranked:
        k = segment_of(w, duration)
        if per.get(k, 0) < CANDS_PER_SEG and all(abs(w["t0"] - c["t0"]) >= sep for c in out):
            out.append(w)
            per[k] = per.get(k, 0) + 1
    return out


def pick(windows, duration):
    """Best candidate of each part of the scene first, then the next best overall; all >= sep
    apart and at least MIN_FINAL."""
    def key(w):
        return -w.get("final", w["score"])
    ok = [w for w in sorted(windows, key=key) if w.get("final", w["score"]) >= MIN_FINAL]
    sep = max(MIN_SEP, duration / 14)
    chosen, seen = [], set()
    for w in ok:
        k = segment_of(w, duration)
        if k not in seen and all(abs(w["t0"] - c["t0"]) >= sep for c in chosen):
            chosen.append(w)
            seen.add(k)
    for w in ok:
        if len(chosen) >= TOP_N:
            break
        if w not in chosen and all(abs(w["t0"] - c["t0"]) >= sep for c in chosen):
            chosen.append(w)
    return sorted(chosen, key=key)[:TOP_N]


def decode_segment(tools, path, t0, t1):
    """Native-fps small gray frames of [t0, t1] (short: the CPU is faster than starting NVDEC)."""
    cmd = [tools.ffmpeg, "-nostdin", "-v", "error", "-ss", f"{t0:.3f}", "-i", path, "-t", f"{t1 - t0:.3f}",
           "-map", "0:v:0", "-vf", f"scale={W}:{H}:flags=area,format=gray", "-f", "rawvideo", "pipe:1"]
    raw = tools.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True).stdout
    return np.frombuffer(raw, np.uint8).reshape(-1, H, W).astype(np.float32)


def find_loop(tools, path, win, fps, shot_lo, shot_hi):
    """Within window +-1 s (inside the shot), pick start/end frames 3-6 s apart that match best,
    comparing the pair and its neighbours so the motion phase lines up too."""
    t0 = max(shot_lo + 0.05, win["t0"] - 1.0)
    t1 = min(shot_hi - 0.05, win["t1"] + 2.0)
    fr = decode_segment(tools, path, t0, t1)[:, ::2, ::2]
    n = len(fr)
    lag = max(1, round(fps / 30))
    typ = float(np.median(np.abs(fr[lag:] - fr[:-lag]).mean(axis=(1, 2)))) + 1e-3 if n > lag else 1.0
    lmin, lmax = int(LOOP_MIN * fps), int(LOOP_MAX * fps)
    flat = fr.reshape(n, -1)
    best = None
    for s in range(1, n - lmin - 2):
        ends = np.arange(s + lmin, min(n - 1, s + lmax + 1))
        if len(ends) == 0:
            break
        cost = np.zeros(len(ends), np.float32)
        for k, wk in ((-1, 0.5), (0, 1.0), (1, 0.5)):
            cost += wk * np.abs(flat[ends + k] - flat[s + k]).mean(axis=1)
        cost /= 2.0
        adj = cost * (1 + 0.05 * (lmax - (ends - s)) / (lmax - lmin + 1))
        j = int(np.argmin(adj))
        if best is None or adj[j] < best[0]:
            best = (float(adj[j]), s, int(ends[j]), float(cost[j]))
    if best is None:
        return None  # the shot is too short for a 3 s loop
    _, s, e, c = best
    nframes = e - s
    return dict(start=round(t0 + s / fps, 3), frames=int(nframes), dur=round(nframes / fps, 3),
                seam_cost=round(c, 2), typical_step=round(typ, 2), seam_ratio=round(c / typ, 2))


def cut(tools, path, start, nframes, src_h, outfile):
    """Hard-cut loop clip, at most 720 p, H.264. NVENC when available."""
    h = min(OUT_H, src_h)
    scale = f"scale=-2:{h}:flags=lanczos" if src_h > h else "null"
    if tools.has_nvenc():
        enc = ["-c:v", "h264_nvenc", "-preset", "p6", "-rc", "vbr", "-cq", "21", "-b:v", "0"]
        tools.gpu["encode"] = "gpu"
    else:
        enc = ["-c:v", "libx264", "-preset", "slow", "-crf", "21"]
        tools.gpu["encode"] = "cpu"
    cmd = [tools.ffmpeg, "-nostdin", "-v", "error", "-ss", f"{start:.3f}", "-i", path,
           "-map", "0:v:0", "-frames:v", str(nframes), "-vf", f"{scale},setsar=1"] + enc + [
           "-pix_fmt", "yuv420p", "-profile:v", "high", "-an", "-movflags", "+faststart", "-y", outfile]
    r = tools.run(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    if r.returncode != 0:
        raise RuntimeError(f"cutting {os.path.basename(outfile)}: {r.stderr.decode(errors='replace').strip()[-300:]}")


def probe(tools, path):
    pr = json.loads(tools.run([tools.ffprobe, "-v", "error", "-select_streams", "v:0", "-show_entries",
                               "stream=avg_frame_rate,height,width,codec_name:format=duration", "-of", "json", path],
                              stdout=subprocess.PIPE, check=True).stdout)
    st = pr["streams"][0]
    num, den = st["avg_frame_rate"].split("/")
    fps = float(num) / float(den) if float(den) else 30.0
    return dict(fps=fps, width=int(st["width"]), height=int(st["height"]),
                codec=st.get("codec_name"), duration=float(pr["format"]["duration"]))


def tuning():
    return dict(version=2, INTENSITY=[INTENSITY_LO, INTENSITY_HI], EXPL=[EXPL_TARGET_LO, EXPL_TARGET_HI],
                EXPL_MAX=EXPL_MAX, GRAPHIC_MAX=GRAPHIC_MAX, MIN_FINAL=MIN_FINAL, RHYTHM=[RHYTHM_GATE, RHYTHM_SAT],
                LUMA=[LUMA_DARK, LUMA_OK], FACE_BASE=FACE_BASE, SEGMENTS=SEGMENTS, TOP_N=TOP_N,
                GRAPHIC_AREA_DOMINANT=GRAPHIC_AREA_DOMINANT, NUDENET_CANDIDATES=NUDENET_CANDIDATES)


# platform details, not detector settings: the same detector must get the same version on
# Windows and Linux
NOT_SETTINGS = {"NO_WINDOW"}


def settings():
    """Every constant that shapes what the detector finds, for detector versioning. Module
    constants are collected automatically, so a new threshold changes the fingerprint
    without anyone remembering to list it."""
    out = {}
    for k, v in sorted(globals().items()):
        if k in NOT_SETTINGS:
            continue
        if k.isupper() and not k.startswith("_") and isinstance(v, (int, float, str, tuple, list)):
            out[k] = list(v) if isinstance(v, tuple) else v
    try:
        import nudenet
        model = os.path.join(os.path.dirname(nudenet.__file__), "320n.onnx")
        with open(model, "rb") as fh:
            out["NUDENET_MODEL_SHA256"] = hashlib.sha256(fh.read()).hexdigest()
        out["NUDENET_VERSION"] = getattr(nudenet, "__version__", "") or _pkg_version("nudenet")
    except Exception as ex:
        out["NUDENET_MODEL_SHA256"] = f"unavailable: {ex}"
    out["ENCODE"] = "h264_nvenc p6 vbr cq21 (CPU fallback libx264 slow crf21), high profile, yuv420p"
    out["CLIPS"] = "per scene: picks, then half near-misses and half rejects (clips_per_scene is a run setting, not part of the detector)"
    return out


def _pkg_version(name):
    from importlib import metadata
    return metadata.version(name)


def choose_clips(found, rank, cap):
    """The windows to cut a clip for: the detector's picks first (rank order), then a sample
    of near-misses and rejects for contrast, about half and half. At least two slots (or as
    many as there are) go to the non-picks when any exist. Returns a set of id(window)."""
    picks = sorted((w for w, _ in found if id(w) in rank), key=lambda w: rank[id(w)])
    near = sorted((w for w, _ in found if id(w) not in rank and not w.get("rejected")), key=lambda w: -w.get("final", 0))
    rej = sorted((w for w, _ in found if id(w) not in rank and w.get("rejected")), key=lambda w: -w.get("final", 0))
    others = len(near) + len(rej)
    n_pick = min(len(picks), cap - min(2, others))
    rem = cap - n_pick
    k_near = min(len(near), (rem + 1) // 2)
    k_rej = min(len(rej), rem - k_near)
    k_near = min(len(near), rem - k_rej)
    return {id(w) for w in picks[:n_pick] + near[:k_near] + rej[:k_rej]}


def recut(tools, outdir, res, cap):
    """Cut clips for up to `cap` windows that have a stored loop point but no clip file yet
    (a scene coming back to rating). Needs no re-detect. Updates res in place; returns the
    number of clips cut."""
    found, rank = [], {}
    for lp in res.get("loops", []):
        found.append((lp["window"], lp["loop"]))
        rank[id(lp["window"])] = lp["rank"]
    for w in res.get("nudenet_candidates", []):
        if w.get("loop") and not any(w is fw for fw, _ in found):
            found.append((w, w["loop"]))
    uncut = [(w, l) for w, l in found if not l.get("file")]
    chosen = choose_clips(uncut, rank, cap)
    n = 0
    for w, l in uncut:
        if id(w) not in chosen:
            continue
        r = rank.get(id(w))
        fn = f"loop{r}.mp4" if r else f"cand_{int(round(w['t0'] * 10)):06d}.mp4"
        cut(tools, res["path"], l["start"], l["frames"], res["src_height"], os.path.join(outdir, fn))
        l["file"] = fn
        n += 1
    return n


def analyze(tools, path, outdir, info, progress=lambda f: None, clips_per_scene=6):
    """Full run for one video into outdir: score, pick, cut clips for the chosen few.
    Returns the result dict (also written as outdir/result.json by the caller)."""
    import time
    timing = {}
    T = time.time()
    frames, scd, audio = run_analysis_decode(tools, path, info.get("codec"), outdir)
    timing["decode"] = round(time.time() - T, 1)
    progress(0.35)
    T = time.time()
    centre_m, border_m, shift, luma = per_frame_features(frames)
    cuts, shot_id = shot_bounds(scd, centre_m, border_m)
    duration = info["duration"]
    windows = score_windows(frames, centre_m, border_m, shift, luma, shot_id, audio, duration)
    timing["features_and_scoring"] = round(time.time() - T, 1)
    progress(0.5)
    T = time.time()
    cands = candidates(windows, NUDENET_SEP, duration)
    nudenet_score(tools, path, cands)
    timing["nudenet"] = round(time.time() - T, 1)
    progress(0.6)
    chosen = pick(cands, duration)
    T = time.time()
    loops = []
    rank = {id(w): i for i, w in enumerate(chosen, 1)}
    # loop points for every candidate (the expensive search is kept, so a later re-cut needs
    # no re-detect), but clip files only for the few that will be rated
    found = []
    for n, w in enumerate(cands):
        sid = w["shot"]
        lp = find_loop(tools, path, w, info["fps"], cuts[sid] / AFPS, cuts[sid + 1] / AFPS)
        if lp is not None:
            found.append((w, lp))
        progress(0.6 + 0.2 * (n + 1) / max(1, len(cands)))
    to_cut = choose_clips(found, rank, clips_per_scene)
    for n, (w, lp) in enumerate(found):
        r = rank.get(id(w))
        if id(w) in to_cut:
            fn = f"loop{r}.mp4" if r else f"cand_{int(round(w['t0'] * 10)):06d}.mp4"
            cut(tools, path, lp["start"], lp["frames"], info["height"], os.path.join(outdir, fn))
            lp["file"] = fn
        if r:
            loops.append(dict(rank=r, window=w, loop=lp))
        else:
            w["loop"] = lp
        progress(0.8 + 0.2 * (n + 1) / max(1, len(found)))
    timing["loops_and_cuts"] = round(time.time() - T, 1)
    timing["total"] = round(sum(timing.values()), 1)
    for f in ("scd.txt", "audio.raw"):
        try:
            os.remove(os.path.join(outdir, f))
        except OSError:
            pass
    loops.sort(key=lambda lp: lp["rank"])
    return dict(nudenet=True, tuning=tuning(), path=path, duration=round(duration, 1),
                src_fps=round(info["fps"], 3), src_height=info["height"], src_width=info["width"],
                analysis_frames=len(frames), shots=len(cuts) - 1, windows_scored=len(windows),
                timing_s=timing, sec_per_min_video=round(timing["total"] / max(1e-6, duration / 60), 2),
                gpu=dict(tools.gpu), loops=loops,
                nudenet_candidates=sorted(cands, key=lambda w: -w.get("final", 0)))
