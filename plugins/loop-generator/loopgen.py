"""Stash plugin task: generate loop candidates for the loop rating page (/loops).

A run works through the scene queue, one scene at a time, until it is stopped. Stop is
graceful: the /loops page or Settings writes <loops folder>/generated/stop.flag
(loopGeneratorStop), the run finishes the scene it is on (clips and import) and exits.
Stash's own task Cancel is a hard kill: the half-done scene lives in a .partial folder
that the next run throws away and redoes, so nothing half-imported is left. Work resumes
where it left off, because every finished scene leaves <loops folder>/generated/<oshash>/result.json (or skip.json), and scenes that
already have loops in Stash are skipped.

Scene order: random among scenes with an O counter of 1 or more (per-run seed, logged); scenes
without one are never used, and the run stops when none are left. Reads scenes through Stash's GraphQL only; it never records a view
or a play. After each scene it calls loopCandidatesImport, so new pairs show up on /loops
straight away.

Input (stdin, Stash raw plugin interface): {"server_connection": {...}, "args": {...}}
args: decode ("cpu" default, or
"gpu" for NVDEC: ~2x slower on the RTX 3070 box, but spares the CPU), note (text stored
with a new detector version). For tests only: minutes (a time budget; default none, run
until stopped), max_scenes, scene_max_minutes (only scenes at most this long)
"""
import hashlib
import random
import json
import os
import shutil
import subprocess
import sys
import threading
import time
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import loopdetect  # noqa: E402

GENERATOR_VERSION = 1


# ---- Stash plugin log protocol: SOH <level> STX <message> on stderr ----
def log(level, msg):
    code = {"trace": "t", "debug": "d", "info": "i", "warning": "w", "error": "e"}[level]
    for line in str(msg).splitlines() or [""]:
        sys.stderr.write(f"\x01{code}\x02{line}\n")
    sys.stderr.flush()


def progress(frac):
    sys.stderr.write(f"\x01p\x02{max(0.0, min(1.0, frac)):.4f}\n")
    sys.stderr.flush()


class Stash:
    def __init__(self, conn):
        host = conn.get("Host") or "localhost"
        if host in ("0.0.0.0", "::", ""):
            host = "localhost"
        self.url = f"{conn.get('Scheme', 'http')}://{host}:{conn['Port']}/graphql"
        self.headers = {"Content-Type": "application/json", "Accept": "application/json"}
        cookie = conn.get("SessionCookie")
        if cookie and cookie.get("Name"):
            self.headers["Cookie"] = f"{cookie['Name']}={cookie['Value']}"
        self.config_dir = conn.get("Dir") or ""

    def gql(self, query, variables=None):
        req = urllib.request.Request(self.url, json.dumps({"query": query, "variables": variables or {}}).encode(),
                                     self.headers)
        with urllib.request.urlopen(req, timeout=600) as r:
            body = json.load(r)
        if body.get("errors"):
            raise RuntimeError("; ".join(e.get("message", str(e)) for e in body["errors"]))
        return body["data"]


def find_tool(stash, configured, name):
    """Stash's configured ffmpeg/ffprobe, else the one Stash downloaded into its config
    folder, else whatever is on PATH."""
    if configured:
        return configured
    exe = name + (".exe" if os.name == "nt" else "")
    for d in (stash.config_dir, os.path.join(stash.config_dir, "ffmpeg")):
        if d and os.path.isfile(os.path.join(d, exe)):
            return os.path.join(d, exe)
    found = shutil.which(name)
    return found or name


SCENES_QUERY = """
query { findScenes(filter: {per_page: -1}) { scenes {
  id title play_count o_counter
  files { path width height duration video_codec fingerprints { type value } }
} } }"""


def ordered_scenes(stash, skip_ids, rng):
    """Scenes Pranav has watched (o_counter >= 1, which he bumps whenever he watches one),
    in random order. No fallback to unwatched scenes."""
    scenes = stash.gql(SCENES_QUERY)["findScenes"]["scenes"]
    scenes = [s for s in scenes if s["files"] and s["id"] not in skip_ids and (s.get("o_counter") or 0) >= 1]
    rng.shuffle(scenes)
    return scenes


def fingerprint(f, kind):
    for fp in f.get("fingerprints") or []:
        if fp["type"] == kind:
            return str(fp["value"])
    return None


def detector_version(note):
    """(fingerprint, settings, code_version, code_hash) of the detector as it is right now."""
    here = os.path.dirname(os.path.abspath(__file__))
    h = hashlib.sha256()
    for name in ("loopdetect.py", "loopgen.py"):
        with open(os.path.join(here, name), "rb") as fh:
            h.update(fh.read().replace(b"\r\n", b"\n"))  # same hash on Windows and Linux checkouts
    code_hash = h.hexdigest()
    settings = loopdetect.settings()
    fp = hashlib.sha256((code_hash + json.dumps(settings, sort_keys=True)).encode()).hexdigest()
    code_version = code_hash[:12]
    try:
        r = subprocess.run(["git", "describe", "--always", "--dirty"], cwd=here, capture_output=True, timeout=10,
                           creationflags=loopdetect.NO_WINDOW)
        if r.returncode == 0 and r.stdout.strip():
            code_version = r.stdout.decode().strip() + "+" + code_hash[:8]
    except Exception:
        pass
    return fp, settings, code_version, code_hash


class Status:
    """<loops folder>/generated/status.json, read by the /loops page (loopGeneratorStatus)."""

    def __init__(self, path):
        self.path = path
        self.data = {}
        self.lock = threading.Lock()

    def update(self, **kw):
        with self.lock:
            self.data.update(kw)
            self.data["updated_at"] = time.strftime("%Y-%m-%dT%H:%M:%S%z")
            tmp = self.path + ".tmp"
            with open(tmp, "w") as fh:
                json.dump(self.data, fh, indent=1)
            os.replace(tmp, self.path)

    def heartbeat(self, every=20):
        """Touch the file while running: a 'running' file that goes quiet means a hard kill."""
        def beat():
            while self.data.get("running"):
                time.sleep(every)
                if self.data.get("running"):
                    self.update()
        threading.Thread(target=beat, daemon=True).start()


def main():
    inp = json.loads(sys.stdin.read() or "{}")
    args = inp.get("args") or {}
    minutes = float(args.get("minutes") or 0)  # 0: no budget, run until stopped
    scene_max_s = float(args.get("scene_max_minutes") or 0) * 60
    max_scenes = int(args.get("max_scenes") or 0)
    stash = Stash(inp["server_connection"])

    cfg = stash.gql("query { configuration { general { ffmpegPath ffprobePath } ui } }")["configuration"]
    folder = ((cfg.get("ui") or {}).get("loopsFolder") or "").strip()
    if not folder:
        raise RuntimeError("Set the Loops folder first (Settings > Interface > This Library)")
    clips_per_scene = max(1, int((cfg.get("ui") or {}).get("loopsClipsPerScene") or 6))
    gen_dir = os.path.join(folder, "generated")
    os.makedirs(gen_dir, exist_ok=True)
    # a run that was cancelled mid-scene leaves a .partial folder: that scene starts over
    for d in os.listdir(gen_dir):
        if d.endswith(".partial"):
            shutil.rmtree(os.path.join(gen_dir, d), ignore_errors=True)
    stop_flag = os.path.join(gen_dir, "stop.flag")
    if os.path.exists(stop_flag):
        os.remove(stop_flag)  # a stale Stop from before this Start

    tools = loopdetect.Tools(find_tool(stash, cfg["general"].get("ffmpegPath"), "ffmpeg"),
                             find_tool(stash, cfg["general"].get("ffprobePath"), "ffprobe"), log,
                             gpu_decode=str(args.get("decode") or "cpu").lower() == "gpu")
    log("info", f"loop generator: {f'{minutes:g} min budget' if minutes else 'until stopped'}, ffmpeg {tools.ffmpeg}, loops folder {folder}, "
                f"decode on the {'GPU (NVDEC)' if tools.gpu_decode else 'CPU'}")

    fp, settings, code_version, code_hash = detector_version(args.get("note"))
    dv = stash.gql("mutation($i: LoopDetectorVersionInput!) { loopDetectorVersion(input: $i) { id is_new diff } }",
                   {"i": {"fingerprint": fp, "settings": settings, "code_version": code_version,
                          "code_hash": code_hash, "note": args.get("note")}})["loopDetectorVersion"]
    # runtime details are recorded with each result but are not part of the fingerprint
    detector = {"fingerprint": fp, "settings": settings, "code_version": code_version, "code_hash": code_hash,
                "runtime": {"platform": sys.platform, "ffmpeg": tools.ffmpeg, "decode_gpu": tools.gpu_decode}}
    log("info", f"detector version {dv['id']} ({code_version}), " + ("NEW" if dv["is_new"] else "unchanged"))
    for line in dv.get("diff") or []:
        log("info", f"  changed: {line}")

    done_dirs = {d for d in os.listdir(gen_dir)
                 if os.path.isfile(os.path.join(gen_dir, d, "result.json"))
                 or os.path.isfile(os.path.join(gen_dir, d, "skip.json"))}
    have_loops = set(stash.gql("query { loopScenesWithLoops }")["loopScenesWithLoops"])
    seed = int(args.get("seed") or time.time_ns() % 1_000_000_000)
    log("info", f"random scene order, seed {seed}")
    scenes = ordered_scenes(stash, have_loops, random.Random(seed))
    if scene_max_s:  # test-only filter
        scenes = [s for s in scenes if 0 < (s["files"][0].get("duration") or 0) <= scene_max_s]
    queue = [s for s in scenes if (fingerprint(s["files"][0], "oshash") or f"scene-{s['id']}") not in done_dirs]
    log("info", f"{len(queue)} watched scenes (O counter >= 1) to go")
    if not queue:
        log("info", "no eligible scenes left (only scenes with an O counter of 1 or more are used): stopping")

    # a scene finished by a run that was killed before its import: import it now
    stash.gql("mutation { loopCandidatesImport { scenes } }")

    status = Status(os.path.join(gen_dir, "status.json"))
    started = time.time()
    budget = minutes * 60 or None
    status.update(running=True, run_started=time.strftime("%Y-%m-%dT%H:%M:%S%z"), budget_minutes=minutes,
                  scenes_this_run=0, scenes_left=len(queue), current_scene=None, gpu=tools.gpu,
                  warnings=tools.warnings, last_error=None, version=GENERATOR_VERSION)
    status.heartbeat()

    all_scenes = {s["id"]: s for s in stash.gql(SCENES_QUERY)["findScenes"]["scenes"]}

    def recut_pass():
        """Scenes due to come back to rating: cut clips from their stored windows."""
        cut_any = False
        for sid in stash.gql("query { loopRecutDue }")["loopRecutDue"]:
            sc = all_scenes.get(sid)
            osh = sc and sc["files"] and fingerprint(sc["files"][0], "oshash")
            rj = osh and os.path.join(gen_dir, osh, "result.json")
            if not rj or not os.path.isfile(rj):
                continue
            with open(rj) as fh:
                res = json.load(fh)
            # The stored path is from wherever the scene was analysed (dev: /mnt/f/...);
            # cut from the path this stash knows the file by.
            res["path"] = sc["files"][0]["path"]
            try:
                n = loopdetect.recut(tools, os.path.join(gen_dir, osh), res, clips_per_scene)
            except Exception as e:  # one unreadable scene must not end the run
                log("warning", f"scene {sid}: recut failed, skipped: {e}")
                continue
            if n:
                tmp = rj + ".tmp"
                with open(tmp, "w") as fh:
                    json.dump(res, fh, indent=1, default=float)
                os.replace(tmp, rj)
                log("info", f"scene {sid} is due back in rating: cut {n} new clips from stored windows")
                cut_any = True
        if cut_any:
            stash.gql("mutation { loopCandidatesImport { scenes } }")

    recut_pass()
    done = 0
    for scene in queue:
        recut_pass()
        elapsed = time.time() - started
        if os.path.exists(stop_flag):
            os.remove(stop_flag)
            log("info", f"stopped on request after {done} scenes ({elapsed / 60:.1f} min)")
            break
        if budget and elapsed >= budget:
            log("info", f"time budget spent after {done} scenes ({elapsed / 60:.1f} min)")
            break
        if max_scenes and done >= max_scenes:
            break
        f = scene["files"][0]
        oshash, md5 = fingerprint(f, "oshash"), fingerprint(f, "md5")
        key = oshash or f"scene-{scene['id']}"
        out = os.path.join(gen_dir, key)
        part = out + ".partial"
        title = scene.get("title") or os.path.basename(f["path"])
        status.update(current_scene={"id": scene["id"], "title": title})

        def skip(reason):
            os.makedirs(out, exist_ok=True)
            with open(os.path.join(out, "skip.json"), "w") as fh:
                json.dump({"scene_id": scene["id"], "oshash": oshash, "reason": reason}, fh)
            log("info", f"skipped scene {scene['id']} ({title}): {reason}")

        if (f.get("width") or 0) <= (f.get("height") or 0):
            skip("not a horizontal video")
            continue
        if not os.path.isfile(f["path"]):
            skip(f"file not found: {f['path']}")
            continue

        log("info", f"scene {scene['id']}: {title} ({(f.get('duration') or 0) / 60:.0f} min)")
        os.makedirs(part, exist_ok=True)
        t_scene = time.time()

        def scene_progress(frac, _t0=elapsed):
            # time-based overall progress; the last scene may overrun the budget a little
            if budget:
                progress(min(0.99, (_t0 + frac * max(1.0, time.time() - t_scene)) / budget))

        try:
            info = loopdetect.probe(tools, f["path"])
            res = loopdetect.analyze(tools, f["path"], part, info, scene_progress, clips_per_scene)
            res.update(scene_id=scene["id"], oshash=oshash, md5=md5, generator_version=GENERATOR_VERSION,
                       detector=detector)
            with open(os.path.join(part, "result.json"), "w") as fh:
                json.dump(res, fh, indent=1, default=float)
            if os.path.isdir(out):
                shutil.rmtree(out)
            os.replace(part, out)
        except Exception as ex:
            shutil.rmtree(part, ignore_errors=True)
            log("error", f"scene {scene['id']} failed: {ex}")
            status.update(last_error=f"scene {scene['id']}: {ex}")
            skip(f"failed: {ex}")
            continue

        imp = stash.gql("mutation { loopCandidatesImport { candidates with_clips scenes unmatched } }")["loopCandidatesImport"]
        done += 1
        took = time.time() - t_scene
        log("info", f"scene {scene['id']} done in {took:.0f} s: {len(res['loops'])} picks, "
                    f"{len(res['nudenet_candidates'])} candidates, {len(os.listdir(out)) - 1} clips; GPU {res['gpu']}; "
                    f"library now {imp['with_clips']} clips in {imp['scenes']} scenes")
        status.update(scenes_this_run=done, scenes_left=len(queue) - done, gpu=tools.gpu,
                      warnings=tools.warnings, last_scene={"id": scene["id"], "title": title, "seconds": round(took)})

    status.update(running=False, current_scene=None, finished_at=time.strftime("%Y-%m-%dT%H:%M:%S%z"))
    progress(1.0)
    if tools.warnings:
        log("warning", "ran partly on the CPU: " + " | ".join(tools.warnings))
    print(json.dumps({"output": f"{done} scenes done"}))


if __name__ == "__main__":
    try:
        main()
    except Exception as ex:
        log("error", f"loop generator: {ex}")
        print(json.dumps({"error": str(ex)}))
        sys.exit(1)
