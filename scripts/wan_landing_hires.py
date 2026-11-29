"""Regenerate landing artwork at 1024x576 with a tighter palette.

Run with D:\\ComfyUI\\venv\\Scripts\\python.exe after ComfyUI is listening
on 127.0.0.1:8188. Overwrites web/public/landing/*.png.
"""
import json
import os
import random
import time
import urllib.request

COMFY = "http://127.0.0.1:8188"
OUT_DIR = r"D:\project laravel\shopeescraper\web\public\landing"

JOBS = [
    (
        "hero-wan",
        "Cinematic abstract 3D render of a marketplace data pipeline, floating translucent "
        "product cards and parcel boxes flowing along luminous streams, deep navy background, "
        "royal blue, indigo and violet light only, soft volumetric glow, subtle bokeh, "
        "premium enterprise SaaS key visual, dark and minimal, wide composition, "
        "no text, no letters, no numbers, no logo, no watermark, no green",
        "text, letters, numbers, words, watermark, logo, people, faces, blurry, low quality, "
        "bright background, white background, cartoon, cluttered, green, teal",
    ),
    (
        "security-wan",
        "Abstract 3D shield built from layered translucent glass panels, floating in deep navy "
        "space, royal blue and violet rim light, fine light particles, subtle perspective grid, "
        "cinematic depth, premium security key visual, minimal, no text, no letters, no numbers, "
        "no logo, no watermark, no green",
        "text, letters, numbers, words, watermark, logo, people, faces, blurry, low quality, "
        "cartoon, cluttered, bright background, green, teal",
    ),
    (
        "cta-wan",
        "Abstract flowing gradient ribbons of royal blue, indigo and violet light over a deep "
        "navy background, smooth glossy 3D waves, soft glow, premium technology banner, "
        "wide composition, minimal, no text, no letters, no numbers, no logo, no watermark, "
        "no green",
        "text, letters, numbers, words, watermark, logo, people, faces, blurry, low quality, "
        "cartoon, cluttered, green, teal",
    ),
]


def workflow(positive, negative):
    return {
        "1": {"class_type": "WanVideoModelLoader", "inputs": {
            "model": "wan2.1_t2v_1.3B_fp16.safetensors",
            "base_precision": "bf16", "quantization": "disabled",
            "load_device": "offload_device"}},
        "2": {"class_type": "LoadWanVideoT5TextEncoder", "inputs": {
            "model_name": "umt5-xxl-enc-fp8_e4m3fn.safetensors", "precision": "bf16"}},
        "3": {"class_type": "WanVideoVAELoader", "inputs": {
            "model_name": "wan_2.1_vae.safetensors", "precision": "fp32"}},
        "4": {"class_type": "WanVideoEmptyEmbeds", "inputs": {
            "width": 1024, "height": 576, "num_frames": 25}},
        "5": {"class_type": "WanVideoTextEncode", "inputs": {
            "positive_prompt": positive, "negative_prompt": negative, "t5": ["2", 0]}},
        "6": {"class_type": "WanVideoSampler", "inputs": {
            "model": ["1", 0], "image_embeds": ["4", 0], "text_embeds": ["5", 0],
            "steps": 24, "cfg": 6.5, "shift": 5.0,
            "seed": random.randint(0, 2**31 - 1),
            "scheduler": "unipc", "riflex_freq_index": 0, "force_offload": True}},
        "7": {"class_type": "WanVideoDecode", "inputs": {
            "samples": ["6", 0], "vae": ["3", 0], "enable_vae_tiling": True,
            "tile_x": 272, "tile_y": 272, "tile_stride_x": 144, "tile_stride_y": 128}},
        "8": {"class_type": "SaveImage", "inputs": {
            "images": ["7", 0], "filename_prefix": "usc-landing-hires"}},
    }


def post(path, payload):
    req = urllib.request.Request(
        COMFY + path,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.loads(r.read())


def get(path, timeout=60):
    with urllib.request.urlopen(COMFY + path, timeout=timeout) as r:
        return r.read()


for attempt in range(60):
    try:
        get("/system_stats", timeout=10)
        print("server ready", flush=True)
        break
    except Exception:
        print("waiting for ComfyUI...", flush=True)
        time.sleep(5)
else:
    raise SystemExit("ComfyUI did not respond")

os.makedirs(OUT_DIR, exist_ok=True)

for name, positive, negative in JOBS:
    print(f"queuing {name}", flush=True)
    res = post("/prompt", {"prompt": workflow(positive, negative)})
    pid = res["prompt_id"]
    images = None
    for _ in range(360):  # up to 30 minutes per image
        time.sleep(5)
        history = json.loads(get(f"/history/{pid}", timeout=30))
        if pid not in history:
            continue
        entry = history[pid]
        status = entry.get("status", {})
        if status.get("status_str") == "error":
            raise SystemExit(f"{name} failed: {entry}")
        if status.get("completed"):
            images = entry["outputs"]["8"]["images"]
            break
    if not images:
        raise SystemExit(f"{name} timed out")

    images = sorted(images, key=lambda item: item["filename"])
    frame = images[len(images) // 2]
    data = get(
        f"/view?filename={frame['filename']}&subfolder={frame.get('subfolder','')}&type={frame.get('type','output')}",
        timeout=60,
    )
    path = os.path.join(OUT_DIR, f"{name}.png")
    with open(path, "wb") as handle:
        handle.write(data)
    print("saved", path, flush=True)

print("done", flush=True)
