# Newznab API

Primary source: Newznab API documentation, https://newznab.readthedocs.io/en/latest/misc/api/ **(verify link)**

Most Usenet indexers (NZBgeek, DrunkenSlug, NZBFinder, NZBPlanet, …) implement this API, with small differences. Always read `t=caps` first and only use what the indexer says it supports.

## Basics
- Endpoint: `<base-url>/api?t=<function>&apikey=<key>&...`. Some indexers use `<base-url>/api/v1/api` — store the full API URL per indexer, not just the host.
- Responses are XML (RSS 2.0 with a `newznab` namespace). `o=json` exists on many indexers, but its shape varies. **Parse XML only.**
- The API key is a secret: redact `apikey=` from every logged URL and error message.

## Functions we use
| `t=` | Purpose | Main parameters |
|---|---|---|
| `caps` | Capabilities: supported searches, limits, categories | (none) |
| `search` | Free-text search | `q`, `cat`, `limit`, `offset`, `maxage` |
| `tvsearch` | TV search | `q`, `season`, `ep`, `tvdbid`, `rid`, `imdbid`, `cat`, `limit`, `offset` |
| `movie` | Movie search | `q`, `imdbid` (digits only, **without** the `tt` prefix), `cat`, `limit`, `offset` |
| `get` | Download the NZB | `id` (the item's guid) |

Common parameters:
- `cat` — comma-separated category ids
- `limit` / `offset` — paging. The maximum is in `caps` under `<limits max=... default=...>`.
- `maxage` — maximum age in days
- `extended=1` — ask for all `newznab:attr` fields in results

## `t=caps` response (shape)
```xml
<caps>
  <server title="..." />
  <limits max="100" default="50" />
  <searching>
    <search available="yes" supportedParams="q" />
    <tv-search available="yes" supportedParams="q,season,ep,tvdbid,imdbid" />
    <movie-search available="yes" supportedParams="q,imdbid" />
  </searching>
  <categories>
    <category id="2000" name="Movies">
      <subcat id="2040" name="HD" />
    </category>
  </categories>
</caps>
```
Turn `supportedParams` into a set. A parameter that is not listed must be filtered locally instead of being sent.

## Search response (shape)
```xml
<rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/">
  <channel>
    <newznab:response offset="0" total="1234" />
    <item>
      <title>Some.Release.2024.1080p.WEB-DL.x264-GRP</title>
      <guid isPermaLink="true">https://indexer.example/details/abc123</guid>
      <link>https://indexer.example/getnzb/abc123.nzb&amp;i=1&amp;r=APIKEY</link>
      <pubDate>Mon, 20 Nov 2026 10:00:00 +0000</pubDate>
      <enclosure url="https://indexer.example/getnzb/abc123.nzb..." length="4294967296" type="application/x-nzb" />
      <newznab:attr name="category" value="2000" />
      <newznab:attr name="category" value="2040" />
      <newznab:attr name="size" value="4294967296" />
      <newznab:attr name="grabs" value="152" />
      <newznab:attr name="usenetdate" value="Mon, 20 Nov 2026 09:58:00 +0000" />
    </item>
  </channel>
</rss>
```
Attributes to read (all optional; missing ones must not break parsing):
- `size`, `category` (can appear several times), `grabs`, `files`, `usenetdate`, `poster`, `group`, `guid`
- TV/movie extras: `season`, `episode`, `tvdbid`, `imdb`, `imdbtitle`, `imdbyear`
- Quality hints, where present: `resolution`, `video`, `audio`
- Completeness or password hints vary by indexer (for example `password`). Treat them as hints only.

Rules:
- Size: prefer `newznab:attr size`, then `enclosure length`.
- Post date: prefer `usenetdate`, then `pubDate`. Dates are RFC 1123/2822 formats; accept both numeric and named zones.
- NZB URL: prefer `enclosure url`, then `link`, then build `t=get&id=<guid>`.

## Errors
Errors come back as HTTP 200 with an `<error code="..." description="..."/>` body:

| Code | Meaning |
|---|---|
| 100 | Incorrect user credentials (bad API key) |
| 101 | Account suspended |
| 102 | Insufficient privileges / not authorized |
| 200 | Missing parameter |
| 201 | Incorrect parameter |
| 202 | No such function |
| 203 | Function not available |
| 300 | No such item |
| 500 | Request limit reached (API hits) |
| 501 | Download limit reached (NZB grabs) |
| 900 | Unknown error |
| 910 | API disabled |

Codes **(verify)** against the primary source. Map 100/101/102/910 to "indexer misconfigured" (disable until the user fixes it), and 500/501 to "rate limited" (back off until the next day or until `Retry-After`).

## Standard categories
| Id | Name | Common subcategories |
|---|---|---|
| 1000 | Console | |
| 2000 | Movies | 2030 SD, 2040 HD, 2045 UHD, 2050 BluRay, 2060 3D |
| 3000 | Audio | 3010 MP3, 3040 Lossless |
| 4000 | PC | |
| 5000 | TV | 5030 SD, 5040 HD, 5045 UHD |
| 6000 | XXX | |
| 7000 | Books | |
| 8000 | Other | |

Subcategory ids **(verify)**. Indexers add their own subcategories. Always build the category tree from `caps`, and use this table only for mapping our `cat:` aliases (`cat:movies`, `cat:tv`, `cat:uhd`).

## Real-world quirks
- Some indexers ignore `offset` past a certain depth. Stop paging when a page returns fewer items than `limit` or the same items again.
- Many indexers rate-limit API calls per day. Cache `caps` (for example 24 h) and search results (short TTL).
- `link` often contains the API key. Never show it in the UI or logs.
