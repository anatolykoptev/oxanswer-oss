"""`oxanswer <command> [args]`: thin dispatcher. Each stage exposes `main(argv: list[str]) -> int`
in the module listed below, imported lazily so one stage's import error never blocks another."""
from __future__ import annotations

import importlib
import sys

COMMANDS = {
    "measure": "oxanswer.measure.cli",
    "new-brief": "oxanswer.measure.brief_cli",
    "diagnose": "oxanswer.diagnose.cli",
    "fix": "oxanswer.fix.cli",
    "traffic": "oxanswer.traffic.cli",
}


def _ui(argv: list[str]) -> int:
    """`oxanswer ui [--port N] [--runs DIR]`: the demo screen (ui/server.py, stdlib only)."""
    import runpy
    from pathlib import Path
    server = Path(__file__).resolve().parents[1] / "ui" / "server.py"
    sys.argv = [str(server), *argv]
    return runpy.run_path(str(server), run_name="oxanswer_ui")["main"](argv)


def main(argv: list[str] | None = None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    if argv and argv[0] == "ui":
        return _ui(argv[1:])
    if argv and argv[0] in ("approve", "reject"):  # shorthand for `oxanswer fix approve|reject ...`
        argv = ["fix", *argv]
    if argv and argv[0] == "run":  # one pipeline runner: the go-workflow DAG
        print("`oxanswer run` is gone: use `flow/bin/oxanswer-flow start <run_id>` (README in flow/)", file=sys.stderr)
        return 2
    if not argv or argv[0] not in COMMANDS:
        print("usage: oxanswer {" + "|".join([*COMMANDS, "ui", "approve", "reject"]) + "} [args]", file=sys.stderr)
        return 2
    return importlib.import_module(COMMANDS[argv[0]]).main(argv[1:]) or 0


if __name__ == "__main__":
    sys.exit(main())
