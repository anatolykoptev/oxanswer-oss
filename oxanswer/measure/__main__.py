"""`python -m oxanswer.measure run <run_id> [--dry-run]` and `python -m oxanswer.measure new-brief ...`.
Functions for the orchestrator: oxanswer.measure.cli.measure(run_id), oxanswer.measure.brief_cli.main(argv)."""
import sys

from . import brief_cli, cli

CMDS = {"run": cli.main, "new-brief": brief_cli.main}

if len(sys.argv) < 2 or sys.argv[1] not in CMDS:
    sys.exit("usage: python -m oxanswer.measure {run <run_id> [--dry-run] | new-brief --domain ... }")
sys.exit(CMDS[sys.argv[1]](sys.argv[2:]) or 0)
