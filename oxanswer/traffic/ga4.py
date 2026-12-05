"""Read-only GA4 pull through the official Google Analytics Data API client (google-analytics-data,
the `traffic` dependency group) with Application Default Credentials. Requests are plain dicts, so
building them needs no client; only `make_client` imports the library."""
from __future__ import annotations

from datetime import datetime

from . import sources

PAGE = 100_000


def _in_list(field: str, values: list[str]) -> dict:
    return {"filter": {"field_name": field, "in_list_filter": {"values": values}}}


def build_request(property_id: str, start: str, end: str, lst: dict, *, events: bool, offset: int = 0) -> dict:
    """Sessions per day, source and medium for the listed sources; with `events`, per contact event
    too (the `sessions` metric by `eventName` counts the sessions in which that event fired)."""
    flt = [_in_list("sessionSource", sources.ga4_sources(lst))]
    dims = ["date", "sessionSource", "sessionMedium"]
    if events:
        dims.append("eventName")
        flt.append(_in_list("eventName", sources.contact_event_ids(lst)))
    return {
        "property": f"properties/{property_id}",
        "dimensions": [{"name": d} for d in dims],
        "metrics": [{"name": "sessions"}],
        "date_ranges": [{"start_date": start, "end_date": end}],
        "dimension_filter": {"and_group": {"expressions": flt}},
        "limit": PAGE,
        "offset": offset,
    }


def _iso(d: str) -> str:
    return datetime.strptime(d, "%Y%m%d").date().isoformat()


def _rows(client, property_id, start, end, lst, events: bool) -> list[dict]:
    out, offset = [], 0
    while True:
        resp = client.run_report(request=build_request(property_id, start, end, lst, events=events, offset=offset))
        for row in resp.rows:
            dv = [v.value for v in row.dimension_values]
            rec = {"date": _iso(dv[0]), "source": dv[1], "medium": dv[2],
                   "ref": sources.referrer_for(lst, dv[1], dv[2])}
            if events:
                rec["event"] = dv[3]
            rec["sessions"] = int(row.metric_values[0].value)
            out.append(rec)
        offset += PAGE
        if offset >= resp.row_count:
            return out


def fetch(client, property_id: str, start: str, end: str, lst: dict) -> dict:
    """The snapshot's `ga4` block. `ref` is the list's referrer id for the row, None when the
    source matches but the medium does not (for example Google paid)."""
    return {"start": start, "end": end,
            "sessions": _rows(client, property_id, start, end, lst, events=False),
            "events": _rows(client, property_id, start, end, lst, events=True)}


def make_client():
    """The official client with ADC. Imported here so the rest of the package needs no gRPC."""
    from google.analytics.data_v1beta import BetaAnalyticsDataClient  # noqa: PLC0415
    return BetaAnalyticsDataClient()
