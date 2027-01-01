"""Exercise browser dictation against the real, isolated local voice and model services."""

import io
import json
import os
from pathlib import Path
import subprocess as sp
import tempfile
import wave


def configure(env, root):
    if not all(Path("/usr/bin", tool).is_file() for tool in ("say", "afconvert")):
        raise RuntimeError("The spoken trial uses local speech synthesis on macOS")
    voice = root / ".local/voice"
    # Only the scripted local example uses this delay. It provides time
    # to speak before the second mission is complete.
    env.update(ENSEMBLE_DEMO_DELAY="4s", ENSEMBLE_VOICE_BIN=str(voice / "build/bin/whisper-cli"),
               ENSEMBLE_VOICE_MODEL=str(voice / "ggml-tiny.en.bin"))


def synthesize(directory, stem, words, public, speaker="Samantha", pace=150):
    sample = Path(directory) / f"{stem}.aiff"
    wav = sample.with_suffix(".wav")
    sp.run(["/usr/bin/say", "-v", speaker, "-r", str(pace), "-o", sample, words],
           check=True, env=public, timeout=30)
    sp.run(["/usr/bin/afconvert", "-f", "WAVE", "-d", "LEI16@16000", "-c", "1",
            sample, wav], check=True, env=public, timeout=15)
    return wav


def run(env, root, out, assess, verify_requests):
    # No customer configuration, database URL, model socket, service keys or
    # trusted test cases are passed to the browser. The service uses a fresh
    # synthetic workspace with a loopback-only origin.
    public = {key: env[key] for key in ("PATH", "HOME")}
    with tempfile.TemporaryDirectory(prefix="ensemble-prompt-") as directory:
        for i, words in enumerate(("Make onboarding better.", "What assumption guided the plan?",
                                   "Please pause this mission.")):
            synthesize(directory, i, words, public)
        sp.run(["node", "web/scripts/voice-pilot.mjs", env["ENSEMBLE_ORIGIN"], directory, out],
               check=True, cwd=root, env=public, timeout=420)

    def cli(*args):
        return json.loads(sp.check_output(["ensemble", *args], env=env, timeout=30))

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
    control = json.loads((out / "pause.json").read_text())
    check = cli("status", control["id"])
    (out / "resumed.json").write_text(json.dumps(check, indent=2)+"\n")
    m, steps = check["mission"], check["effects"]
    expected = ["1-branch", "2-pull-request", "3-checks", "4-issue"]
    # The scripted demo creates four local receipts. Require every target
    # and its local reference, and rule out any actual publication grant.
    if (control["id"] == mid or m["state"] != "delivered" or m["revision"] != 1 or
            m["id"] != control["id"] or m["mode"] != "local" or m["publish"] or
            m["held"] or m["spent"] or m.get("deviceTurns") or
            [e["target"] for e in steps] != expected or
            any(e["state"] != "confirmed" or e["reference"] != "local://" + m["id"] + "/" + e["target"]
                for e in steps) or any(row["kind"] == "question" for row in check["messages"])):
        raise RuntimeError("The separate spoken intervention changed the mission or its permissions")
    print("Second scripted mission paused by voice, resumed by hand and delivered on revision one")

def inspect_phrases():
    """Report acoustic ambiguity. This experiment cannot send a mission command."""
    env = {}
    configure(env, Path(__file__).resolve().parents[1])
    public = {key: os.environ[key] for key in ("PATH", "HOME")}
    command = [env["ENSEMBLE_VOICE_BIN"], "-m", env["ENSEMBLE_VOICE_MODEL"], "-nt", "-np",
               "-ng", "-t", "3", "-l", "en", "-otxt", "-of", "-", "-f", "-"]
    choices = ("Pause this mission.", "Please pause this mission.", "Put this mission on hold.")
    near = ("Do not pause this mission.", "Please do not pause this mission.",
            "Please pass this mission.", "Please pause his mission.", "Please pause this mission?",
            "Do not put this mission on hold.", "Put his mission on hold.", "Put this mission on hold?")
    triggers = {phrase.lower().rstrip(".") for phrase in choices}
    for words in choices + near:
        exact, offers = 0, 0
        for speaker in ("Samantha", "Daniel", "Karen"):
            for pace in (130, 150, 180):
                with tempfile.TemporaryDirectory(prefix="ensemble-synthetic-") as directory:
                    sample = synthesize(directory, "voice", words, public, speaker, pace)
                    with wave.open(str(sample), "rb") as reader:
                        if (reader.getnchannels(), reader.getsampwidth(), reader.getframerate()) != (1, 2, 16000):
                            raise RuntimeError("Unexpected speech format")
                        pcm = reader.readframes(reader.getnframes())
                    audio = io.BytesIO()
                    with wave.open(audio, "wb") as stream:
                        stream.setnchannels(1)
                        stream.setsampwidth(2)
                        stream.setframerate(16000)
                        # Retain the original acoustic probe's 160 ms lead and add
                        # silence to reach 4.5 seconds for each probe.
                        stream.writeframes((bytes(5120) + pcm).ljust(144000, bytes(1)))
                    heard = sp.check_output(command, input=audio.getvalue(), cwd=directory,
                                            env={"LANG": "C"}, timeout=12).decode().strip()
                    exact += words == heard
                    key = heard.lower()
                    if key.endswith((".", "!")):
                        key = key[:-1]
                    offers += key in triggers
                    if heard != words:
                        print(f"  {speaker} at {pace} · {words!r} transcribed as {heard!r}", flush=True)
        print(f"{words!r} · exact {exact}/9 · matches a pause phrase {offers}/9", flush=True)


if __name__ == "__main__":
    inspect_phrases()
