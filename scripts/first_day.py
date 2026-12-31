"""Build the offline example from two specifically reviewed Git handoffs."""
from base64 import b64encode
from hashlib import sha256
import os
from pathlib import Path
import subprocess as sp
import tempfile

from handoff import require

ROOT = Path(__file__).resolve().parents[1]
# This is a fixed local illustration. Never run arbitrary owner bundles in
# a browser. The pins are independent of patches, receipts and Git names.
PINS = {
    "destination": ("fd9e5ab7bef5ad7c76ccbcc912430d4db4f0e77a5768d86e5f0c6b5b43c034b7",
                    "b347d7a08d7b9dd0f75cfd299792a23f07c71264cc4fc5884ae03e50ce3bebe9"),
    "invitation": ("a8f3eb0cc6bda88e1866283758a533951e23c939028ea819adeada864b781e09",
                   "5b1609acc9d91ea1c9e58824bd6f1bbb152c187f25a2978967612a85f223d144"),
    "setup": ("bd51896885e13d81e747852113e2f952f52f784a94e748770c2e23893e574b89",
              "6585f23dbce2927d81f19ad156ec5453c4855a9ebaeefeef6eec11ba9c818d72"),
}


def reviewed(data, name, side):
    require(sha256(data).hexdigest() == PINS[name][side], "unreviewed walkthrough input " + name)
    return data.decode("ascii")


def render(repo, base, commits, destination):
    require(set(commits) == {"return", "setup"}, "need both reviewed changes")
    env = dict(PATH=os.environ["PATH"], HOME=str(repo), LC_ALL="C", GIT_CONFIG_NOSYSTEM="1",
               GIT_CONFIG_GLOBAL=os.devnull, GIT_ALLOW_PROTOCOL="file", GIT_TERMINAL_PROMPT="0")
    code = []
    for side, label in enumerate(["original", "proposed"]):
        code.append(f"const {label} = (() => {{")
        for name in PINS:
            revision = (commits["setup" if name == "setup" else "return"] if side else base)
            spec = revision + ":examples/intake/" + name + ".js"
            raw = sp.check_output(["git", "--no-replace-objects", "cat-file", "blob", spec],
                                  cwd=repo, env=env, timeout=10)
            code.append(reviewed(raw, name, side))
        code.append("return Object.freeze({destination,currentInvitation,setupStatus})})()")
    directory = ROOT / "examples" / "first-day"
    script = '"use strict";\n' + "\n".join(code) + ";\n" + (directory / "first-day.js").read_text()
    style = (directory / "first-day.css").read_text()
    html = (directory / "index.template.html").read_text()

    def pin(s):
        return "sha256-" + b64encode(sha256(s.encode()).digest()).decode()

    for key, part in {"STYLE_HASH": pin(style), "SCRIPT_HASH": pin(script), "ORIGINAL": base[:9],
                      "RETURN": commits["return"][:9], "SETUP": commits["setup"][:9],
                      "STYLE": style, "SCRIPT": script}.items():
        marker = "{{" + key + "}}"
        require(html.count(marker) == 1, "incorrect marker " + key)
        html = html.replace(marker, part)
    destination.parent.mkdir(exist_ok=True, mode=0o700)
    with tempfile.NamedTemporaryFile(dir=destination.parent, delete=False) as out:
        out.write(html.encode("utf-8"))
    os.replace(out.name, destination)
    print("Open", destination.relative_to(ROOT))
