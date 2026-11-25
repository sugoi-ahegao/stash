# Loop Generator (Stash plugin)

Finds short hard-cut loops in scenes for the loop rating page (`/loops`). It is the loop
part of the featured-loops prototype (detector v2), run as a Stash task.

- **Task:** "Generate loops (10 min)", in Settings › Tasks › Plugin Tasks or as the button
  on `/loops`. Each run works for 10 minutes, one scene at a time, and stops at a scene
  boundary, so the last scene can run a few minutes over. Each click queues another run;
  Stash runs its queue one job at a time, so the GPU is only ever used by one run. Cancel it
  in the task queue.
- **Order:** played scenes first (play count + O count, most first). Unplayed scenes only
  once every played one is done. Portrait videos are skipped (horizontal loops only).
- **Resume:** each finished scene leaves `<loops folder>/generated/<oshash>/result.json`
  (or `skip.json` if it was skipped or failed), and scenes that already have loops are
  skipped. A cancelled run's half-done scene starts over next time. Delete a scene's
  folder to redo it.
- **Output:** for every candidate window (picks, near-misses and rejects), a 720p H.264
  clip and its features in `result.json`, with the source file's oshash/md5. After each
  scene the plugin calls `loopCandidatesImport`, so the new pairs appear on `/loops`
  straight away. Results go into `loops.sqlite`, never into Stash's database. Reading
  scenes never records a view or a play.
- **Status:** `<loops folder>/generated/status.json`, shown on `/loops`.

## GPU

The GPU (RTX 3070) is the expected path:

| Step | GPU | CPU fallback |
|---|---|---|
| Analysis decode (the slow part) | CPU by default. Opt in to NVDEC with the task arg `decode: gpu` (`h264_cuvid` etc.): measured about 2x slower than the 24-core CPU here (4K, 5 min: 42 s vs 20 s), but it spares the CPU | ffmpeg software decode |
| NudeNet (explicitness, face) | onnxruntime-gpu, CUDA provider, capped at 1.5 GB VRAM | onnxruntime CPU |
| Clip encode | NVENC (`h264_nvenc`) | libx264 |

If a step can't use the GPU, it runs on the CPU, logs a warning in the task log, and
`/loops` shows "The last run used the CPU for …". Each `result.json` records what ran
where (`"gpu": {"decode": …, "nudenet": …, "encode": …}`).

## Requirements

- Stash's ffmpeg/ffprobe (from Settings › System, else the copy Stash keeps in its config
  folder, else `PATH`). NVDEC and NVENC need an ffmpeg built with NVIDIA support. The
  builds Stash downloads on Windows have it.
- Python 3.10–3.12 with the packages in `requirements.txt`, plus `nudenet` installed with
  `--no-deps`.
- Settings › Interface › This Library › **Loops folder**: where clips and results go.

### One-time setup on Windows (prod)

1. Install Python 3.12 for Windows (python.org). Tick "Add python.exe to PATH" or note
   its path.
2. Copy this folder to `C:\Users\Pranav\.stash\plugins\loop-generator\`.
3. Make a venv for it and install the packages (PowerShell):

   ```powershell
   cd C:\Users\Pranav\.stash\plugins\loop-generator
   py -3.12 -m venv .venv
   .venv\Scripts\python -m pip install --upgrade pip
   .venv\Scripts\python -m pip install -r requirements.txt
   .venv\Scripts\python -m pip install --no-deps nudenet==3.4.2
   ```

4. CUDA and cuDNN come from pip, not from a system install. `onnxruntime-gpu[cuda,cudnn]
   ==1.32.0` pulls the NVIDIA wheels it was built against: CUDA runtime 13.x
   (`nvidia-cuda-runtime` 13.5, `nvidia-cublas` 13.10, `nvidia-cufft` 12.5,
   `nvidia-curand` 10.4, `nvidia-nvjitlink` 13.5) and cuDNN 9 (`nvidia-cudnn-cu13`
   9.28). The plugin loads them with `onnxruntime.preload_dlls()`. You only need an
   NVIDIA driver that supports CUDA 13: `nvidia-smi` must show "CUDA Version" 13.0 or
   higher. The dev test ran on driver 617.42 (CUDA 13.4).
5. Check the GPU path:

   ```powershell
   .venv\Scripts\python -c "import onnxruntime as o; o.preload_dlls(); print(o.get_available_providers())"
   ```

   The list must include `CUDAExecutionProvider`.
6. Point Stash at that Python: Settings › System › Python path =
   `C:\Users\Pranav\.stash\plugins\loop-generator\.venv\Scripts\python.exe`. This setting
   is global: other Python plugins would use this venv too.
7. Settings › Plugins › Reload plugins. Set the Loops folder. Then run the task.

### Dev (WSL)

Generation doesn't run in dev or worktrees, on purpose: `scripts/prod pull-data` copies
production's plugins and drops `python_path`, so the task runs on Linux `python3`, which
lacks these packages. Rating and browsing loops work there on the copied clips.
(docs/codebase/11-production-and-dev.md, "Loop generation is production-only")

To generate in a checkout anyway, as the `feature-loops` worktree did: make a Linux venv
(`python3 -m venv .local/loopgen-venv`, then the same pip installs), symlink
`.local/plugins/loop-generator` to this folder, and set the Python path to
`.local/loopgen-venv/bin/python`.

## Files

- `loop-generator.yml`: the plugin manifest (raw interface, one task).
- `loopgen.py`: the task: talks to Stash's GraphQL, picks scenes, keeps to the time
  budget, writes status, imports.
- `loopdetect.py`: the detector, ported from the prototype
  (`git show archive/featured-loops:prototypes/loop-detect/LEARNINGS.md` has its settings
  and history).
