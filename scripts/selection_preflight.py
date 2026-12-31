"""Exercise every synthetic job in the four prospective routing catalogs."""

from hashlib import sha256
import json
from pathlib import Path
import subprocess as sp
from tempfile import TemporaryDirectory

from selection_catalogs import league, studio
from intent_catalogs import welcome, ferry


def exercise(root):
    # The caller builds both tools from this checkout. Only the four
    # hard-coded fixtures below receive local execution approval.
    executable = root / ".local/bin/isa"
    module = root / ".local/inference/invitecheck.wasm"
    checker = sha256(module.read_bytes()).hexdigest()

    def cli(*args):
        return json.loads(sp.check_output([executable, "corpus", *args], cwd=root, timeout=90))

    with TemporaryDirectory(dir=root / ".local") as tmp:
        for catalog in (studio, league, welcome, ferry):
            seen, total, jobs = set(), 0, 0
            for file in catalog.packages(Path(tmp)):
                manifest = cli("check", file)
                if (manifest["digest"] in seen or manifest["jobs"] != 2 or manifest["cases"] != 20):
                    raise ValueError("unexpected or repeated program")
                seen.add(manifest["digest"])
                for job in ("1", "2"):
                    r = cli("grade", "--manifest-id", manifest["digest"], "--checker-id", checker,
                            "--job", job, "--module", module, file)
                    g = r["grade"]
                    if (r["source"] != "local_job" or r["manifest"] != manifest["digest"] or
                            g["checker"] != checker or g["number"] != int(job) or
                            g["count"] != 10 or g["passed"] != 10 or r["differences"] != 0):
                        raise ValueError("unexpected grade for " + file.stem)
                    jobs += 1
                    total += g["count"]
                print(catalog.base, file.stem, "· both jobs passed", flush=True)
            if (len(seen), jobs, total) != (5, 10, 100):
                raise ValueError("incomplete catalog")
            print(catalog.base, "· 5 programs · 10 jobs · all 100 expected answers matched")


if __name__ == "__main__":
    exercise(Path(__file__).resolve().parents[1])
