import json

from oxanswer.diagnose import schema

LD = {"@context": "https://schema.org", "@graph": [
    {"@type": "AutoRepair", "name": "X", "address": {"@type": "PostalAddress"},
     "hasOfferCatalog": {"@type": "OfferCatalog", "itemListElement": [{"@type": "Offer", "itemOffered": {"@type": ["Service", "Thing"]}}]}},
    {"@type": "FAQPage", "mainEntity": [{"@type": "Question", "acceptedAnswer": {"@type": "Answer"}}]}]}

HTML = f"""<html><head><title>Lighting module repair | Acme</title>
<meta name="description" content="Fix it"><link rel="canonical" href="https://x.test/a">
<script type="application/ld+json">{json.dumps(LD)}</script>
<script type="application/ld+json">{{broken json</script>
<script>var hidden = "SHOULD NOT APPEAR";</script><style>.a{{}}</style></head>
<body><h1>lighting module repair</h1><p>We repair the lighting module for $200. Same-day, with 12-month warranty. Call (415) 555-0100.</p>
<h2>How long?</h2><a href="/a">a</a><div itemscope itemtype="https://schema.org/Review"></div></body></html>"""


def test_jsonld_types_flattened_across_graph_lists_and_nesting():
    types, bad = schema.jsonld_types([json.dumps(LD), "{nope"])
    assert types[:2] == ["AutoRepair", "PostalAddress"]
    assert {"OfferCatalog", "Offer", "Service", "Thing", "FAQPage", "Question", "Answer"} <= set(types)
    assert bad == 1


def test_analyze_html_extracts_text_facts_and_ignores_script_style():
    a = schema.analyze_html(HTML)
    assert a["title"] == "Lighting module repair | Acme"
    assert a["h1"] == ["lighting module repair"] and a["h2"] == ["How long?"]
    assert "FAQPage" in a["schema_types"] and a["has_faq_schema"]
    assert "Review" in a["schema_types"]  # microdata itemtype
    assert a["jsonld_blocks"] == 2 and a["jsonld_unparsable"] == 1
    assert "SHOULD NOT APPEAR" not in a["text_excerpt"]
    assert a["prices"] == ["$200"] and a["has_phone"] and a["mentions_warranty"] and a["mentions_lead_time"]
    assert a["canonical"] == "https://x.test/a" and a["meta_description"] == "Fix it"
    assert not a["js_only_suspect"]


def test_spa_shell_is_flagged_js_only():
    shell = "<html><head>" + "<script src=x.js></script>" * 200 + "</head><body><div id=root></div></body></html>"
    a = schema.analyze_html(shell)
    assert a["words"] < 10 and a["js_only_suspect"]


# Mutation: schema.py:101 (`s = "".join(piece + " " for piece in flow)`) reverted to the old collapse
# `s = " ".join(piece for piece in flow if piece != "\n")` drops every block break, so the list
# collapses to one line and this test goes red.
def test_list_items_and_paragraphs_keep_line_breaks_in_excerpt():
    html = ("<html><body><p>Services we offer</p><ul><li>Delivery and setup</li>"
            "<li>A technician on site</li><li>Teardown<br>after the event</li></ul>"
            "<p>Call   us</p><p> </p></body></html>")
    ex = schema.analyze_html(html)["text_excerpt"]
    assert ex.split("\n") == ["Services we offer", "Delivery and setup", "A technician on site",
                              "Teardown", "after the event", "Call us"]
