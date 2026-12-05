"""Credentials come from the macOS Keychain at run time. Never print or log them."""
from __future__ import annotations

import re
import subprocess


def _security(*args: str) -> str:
    r = subprocess.run(["security", *args], capture_output=True, text=True)
    if r.returncode != 0:
        raise RuntimeError(f"Keychain lookup failed for {args[1:3]}")
    return r.stdout


def dataforseo_auth() -> tuple[str, str]:
    """(login, password) from Keychain service `dataforseo-api` (account = login, -w = password)."""
    meta = _security("find-generic-password", "-s", "dataforseo-api")
    m = re.search(r'"acct"<blob>="([^"]*)"', meta)
    if not m:
        raise RuntimeError("dataforseo-api: no account field in Keychain item")
    return m.group(1), _security("find-generic-password", "-s", "dataforseo-api", "-w").strip()


def anthropic_key() -> str:
    return _security("find-generic-password", "-s", "anthropic-api-key-hackathon", "-w").strip()
