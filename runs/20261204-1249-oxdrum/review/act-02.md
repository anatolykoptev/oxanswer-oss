# Review: Add Organization/LocalBusiness and Service schema across job pages

- action: `act-02` (schema)  status: **needs_facts**  approval: **pending**
- draft: `drafts/act-02.md`  sha256: `0627187597b48e0b`
- claims: 4 checked, 0 unverified; 0 caught in the first draft and cut or rewritten
- proposed page: `schema-localbusiness`  target to extend: new page

## Draft

```json
{
  "@context": "https://schema.org",
  "@type": "LocalBusiness",
  "@id": "https://oxdrum.com/#business",
  "name": "OxDrum",
  "email": "hello@oxdrum.com",
  "description": "OxDrum plans events and delivers their sound, lighting and stage, from the Bay Area to Los Angeles.",
  "url": "https://oxdrum.com/",
  "founder": "Anatoly Koptev"
}
```


## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | business name is OxDrum | `site:name` https://oxdrum.com/ | exact string match against the fact |
| verified | email is hello@oxdrum.com | `site:email` https://oxdrum.com/contact | exact string match against the fact |
| verified | description is OxDrum plans events and delivers their sound, lighting and stage, from the Bay Area to Los Angeles. | `site:footerBlurb` https://oxdrum.com/ | exact string match against the fact |
| verified | founder is Anatoly Koptev | `site:founder` https://oxdrum.com/about | exact string match against the fact |

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-02 --by <name>`
