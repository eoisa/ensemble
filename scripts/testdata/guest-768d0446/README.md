# Original four-file study checker

These are the eight first-party source files and two module manifests used to build the archived checker at [4a52be7](https://github.com/eoisa/isa-harness/tree/4a52be7). The guest is rebuilt from source on replay. The recorded SHA-256 digest is checked before any study comparison. This folder does not contain a binary or vendored dependencies.

Keep this copy frozen. It is for the synthetic records in `scripts/community_audit.py` only. Build new checks from the active `examples/invitecheck` package. A new checker needs its own recorded digest and a fresh baseline.
