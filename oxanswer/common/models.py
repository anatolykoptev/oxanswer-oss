"""One source of truth for which provider and model each LLM role uses, and what it costs.

Providers: `local` (OpenAI-compatible server, default oMLX on this Mac, free) and `anthropic`.
Every role defaults to local except the verifier (see ROLE_PROVIDER). Switches (env):
  OXANSWER_PROVIDER=anthropic|local      every role on that provider (Anthropic: haiku, verifier sonnet)
  OXANSWER_PROVIDER_<ROLE>=local|anthropic   one role
  OXANSWER_MODEL_<ROLE>=<model id>       model for that role on its provider
  OXANSWER_LOCAL_URL / OXANSWER_LOCAL_MODEL  the local server (default http://127.0.0.1:8098/v1, local-llm)
The assistant being *measured* (measure/engines.py "claude") is not a role here.
"""
from __future__ import annotations

import os

HAIKU = "claude-haiku-5-5"
SONNET = "claude-sonnet-5-5"

ROLES = ("parse", "diagnose", "interview", "writer", "humanizer", "extractor", "verifier")
# parse: answer -> businesses named. diagnose: plan, gaps, partners. interview: expert questions.
# writer: draft, rewrite, question filter. humanizer: strips AI tells from a draft, behind the fact-diff gate. extractor: atomic claims. verifier: strict supported/contradicted/no_evidence judge.

DEFAULT_PROVIDER = "local"
# The one role that stays on Anthropic: on the seeded eval (eval/factcheck_results.*.json) the local model as
# verifier gave 3/69 false rejections (limit 2) and haiku 4/69 + 1 missed lie; sonnet gave 1/69 and 67/67.
ROLE_PROVIDER = {"verifier": "anthropic"}
LOCAL_URL = os.environ.get("OXANSWER_LOCAL_URL", "http://127.0.0.1:8098/v1")
LOCAL_MODEL = os.environ.get("OXANSWER_LOCAL_MODEL", "local-llm")
# model used when a role runs on Anthropic
ANTHROPIC_MODELS = {r: HAIKU for r in ROLES} | {"verifier": SONNET}

# USD per million tokens (input, output), first-party list prices. Local is free.
PRICES = {SONNET: (2.0, 10.0), HAIKU: (0.10, 0.50)}


def _check(role: str) -> None:
    if role not in ROLES:
        raise KeyError(f"unknown model role {role!r}; known: {list(ROLES)}")


def provider(role: str) -> str:
    _check(role)
    p = (os.environ.get(f"OXANSWER_PROVIDER_{role.upper()}") or os.environ.get("OXANSWER_PROVIDER")
         or ROLE_PROVIDER.get(role) or DEFAULT_PROVIDER)
    if p not in ("local", "anthropic"):
        raise ValueError(f"OXANSWER_PROVIDER for {role!r} must be 'local' or 'anthropic', got {p!r}")
    return p


def model(role: str) -> str:
    p = provider(role)
    over = os.environ.get(f"OXANSWER_MODEL_{role.upper()}")
    if over:
        return over
    return LOCAL_MODEL if p == "local" else ANTHROPIC_MODELS[role]


def spec(role: str) -> tuple[str, str]:
    return provider(role), model(role)


def tag(role: str) -> str:
    """'provider:model' - what cache keys and logs carry."""
    return "%s:%s" % spec(role)


def cost(provider_name: str, model_id: str, input_tokens: int, output_tokens: int) -> float:
    if provider_name == "local":
        return 0.0
    pin, pout = PRICES.get(model_id, PRICES[SONNET])  # unknown model: priced as Sonnet (upper bound)
    if os.environ.get("OXANSWER_PRICE_IN"):
        pin = float(os.environ["OXANSWER_PRICE_IN"])
    if os.environ.get("OXANSWER_PRICE_OUT"):
        pout = float(os.environ["OXANSWER_PRICE_OUT"])
    return (input_tokens * pin + output_tokens * pout) / 1e6
