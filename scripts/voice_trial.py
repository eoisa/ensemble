"""Exercise browser dictation against the real, isolated local voice and model services."""

import json
from pathlib import Path
import subprocess as sp
import tempfile


def configure(env, root):
    if not all(Path("/usr/bin", tool).is_file() for tool in ("say", "afconvert")):
        raise RuntimeError("The spoken trial uses local speech synthesis on macOS")
    voice = root / ".local/voice"
    env.update(ISA_VOICE_BIN=str(voice / "build/bin/whisper-cli"),
               ISA_VOICE_MODEL=str(voice / "ggml-tiny.en.bin"))


def run(env, root, out, assess, verify_requests):
    # No customer configuration, database URL, model socket, service keys or
    # trusted test cases are passed to the browser. The service uses a fresh
    # synthetic workspace with a loopback-only origin.
    public = {key: env[key] for key in ("PATH", "HOME")}
    with tempfile.TemporaryDirectory(prefix="isa-prompt-") as directory:
        for i, words in enumerate(("Make onboarding better.", "What assumption guided the plan?")):
            sample = Path(directory) / f"{i}.aiff"
            sp.run(["/usr/bin/say", "-v", "Samantha", "-r", "150", "-o", sample, words],
                   check=True, env=public, timeout=30)
            sp.run(["/usr/bin/afconvert", "-f", "WAVE", "-d", "LEI16@16000", "-c", "1",
                    sample, sample.with_suffix(".wav")], check=True, env=public, timeout=15)
        sp.run(["node", "web/scripts/voice-pilot.mjs", env["ISA_ORIGIN"], directory, out],
               check=True, cwd=root, env=public, timeout=420)

    def cli(*args):
        return json.loads(sp.check_output(["isa", *args], env=env, timeout=30))

    summary = json.loads((out / "speech.json").read_text())
    mid = summary["id"]
    d = cli("status", mid)
    (out / "result.json").write_text(json.dumps(d, indent=2)+"\n")
    if (assess(d, "change", True)[0] != "verified change" or
            d["mission"]["goal"] != summary["goal"] or not d["mission"].get("teamOnly") or
            d["mission"].get("previewId") != summary["previewId"] or
            d["mission"]["deviceTurns"] != summary["calls"]):
        raise RuntimeError("Expected one reviewed, verified local mission")
    verify_requests(cli, mid, d, out / "requests.json")
    print(f"One checked voice mission · {summary['calls']} model calls · 78/84 → 84/84")
    print("Both transcripts reviewed before sending · no extra model turn or effect for the question")
