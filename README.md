# Beverage Plant Production Tracker

Follows soft drinks from the syrup room through filling to the pallet. It knows which syrup is in which lot, asks for the right cleaning between two drinks, holds pallets after a bad check, and shows where syrup and line time were lost.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run
through its pages, forms and API with test data, and by unit tests for Brix correction, mixing, cleaning rules, pallet holds and line figures.
It has not been used in production and was not connected to a real filler, mixer, flow meter or laboratory device. See [Limits](#limits).

## Features

- **Syrup batches** with a recipe for 1000 litres, weighed amounts with lots, tolerance, Brix and volume test. For syrup that is too strong or too weak, the page calculates the water or sugar to add.
- **Life of the syrup**: old syrup cannot be filled. A shift leader can extend it once with a reason.
- **Cleaning rules** for tanks and lines: nothing, rinse or CIP, depending on allergen, strength of flavour and colour, and the time since the last CIP. A batch or lot cannot start on equipment that is not clean enough.
- **Filling runs** with syrup used, counters, quality checks for Brix, CO2, fill and closures, stops and pallets.
- **Pallet hold**: a bad check holds every pallet since the last good check and until the next one. A shift leader frees or scraps them.
- **Line figures**: efficiency, availability, performance, quality, syrup yield and overfill of each lot.
- **Plant now**: tanks with content and time left, lines with stops, checks that are due, pallets to decide.
- **Trace** from a material lot to the lots on the containers, and back.
- **Report** by line and drink, with stop reasons and syrup losses. CSV export.
- **CSV import** of line counters and a JSON API for machines.

## Set up

1. Under Plant rules enter the tolerances, the time between checks and CIP, and the stop reasons.
2. Add the drinks with their limits and the syrup recipe.
3. Add tanks and lines, then the articles.
4. Book the first CIP of every tank and line. Without it nothing can start.

## Rules and formulas

- Density of syrup = 1 + Brix ÷ (258.6 − Brix ÷ 258.2 × 227.1). This is an approximation for sucrose at 20 °C.
- Brix of the drink from syrup and ratio = density × Brix ÷ (density + parts of water × 0.9982). The page of a drink warns if this does not fit the target.
- Water to add = litres × density × (Brix ÷ target − 1) ÷ 0.9982. Sugar to add = litres × density × (target − Brix) ÷ (100 − target).
- CIP is needed if the drink before contains an allergen that the next one does not contain, if it has a higher strength, or if the last CIP is older than the limit. Between other different drinks a rinse is needed. A cleaning counts only if the final rinse was clean.
- Efficiency = packed ÷ (nominal speed × (time − planned stops)). It equals availability × performance × quality.
- Availability = running time ÷ (time − planned stops). Performance = filled ÷ (nominal speed × running time). Quality = packed ÷ filled.
- Syrup yield = packed litres ÷ (syrup × (1 + parts of water)). Packed litres use the nominal content.
- Held pallets count as packed until they are scrapped.
- Overfill = (mean fill of all checks − nominal content) × filled containers.
- A pallet is held if the last check before it or the first check after it was not good. A decided pallet keeps its state.
- Batches and lots keep the limits that were valid when they started.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later and nothing else.

    go run .

Open http://127.0.0.1:8081 and enter the setup code printed in the terminal.

| Variable | Default | Meaning |
|---|---|---|
| `ADDR` | `127.0.0.1:8081` | listen address |
| `DATA_DIR` | `data` | data folder; one running copy per folder |
| `TLS_CERT`, `TLS_KEY` | – | serve HTTPS |
| `COOKIE_SECURE` | – | set to `true` behind an HTTPS proxy |

## Counter file

    lot,filled,rejected
    L6125A,48200,310

The counters run from the start of the lot. Semicolons are accepted. One wrong line stops the whole file.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Plant now | `/dashboard` | Viewer |
| Syrup batches | `/syrup` | Viewer |
| Filling runs | `/runs` | Viewer |
| Tanks and lines | `/equipment` | Viewer |
| Trace a lot | `/trace` | Viewer |
| Report | `/report` | Viewer |
| Import counters | `/import` | Operator |
| Drinks | `/beverages` | Viewer |
| Articles | `/articles` | Viewer |
| Plant rules | `/settings` | Shift leader |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
|---|---|
| Viewer | see everything, trace, export, print |
| Operator | also syrup batches, filling runs, checks, counters, stops, pallets, cleaning and import |
| Shift leader | also drinks, recipes, articles, tanks, lines and plant rules, longer syrup life, dumping, held pallets |
| Administrator | also users, API tokens, audit trail, backup |

## API

Create a token under API tokens.

    TOKEN=...
    BASE=http://127.0.0.1:8081/api/v1

    curl $BASE/lines -H "Authorization: Bearer $TOKEN"
    curl $BASE/tanks -H "Authorization: Bearer $TOKEN"
    curl $BASE/runs/L6125A -H "Authorization: Bearer $TOKEN"
    curl -X POST $BASE/runs/L6125A/counters -H "Authorization: Bearer $TOKEN" -d '{"filled":48200,"rejected":310}'
    curl -X POST $BASE/runs/L6125A/checks -H "Authorization: Bearer $TOKEN" -d '{"brix":11.1,"co2":3.8,"fill_ml":501,"caps_tight":true}'
    curl -X POST $BASE/runs/L6125A/stops -H "Authorization: Bearer $TOKEN" -d '{"reason":"Filler"}'
    curl -X POST $BASE/runs/L6125A/resume -H "Authorization: Bearer $TOKEN" -d '{}'

Times are optional: `at` for checks and resume, `from` and `to` for stops, for example `"2026-05-04T08:30:00Z"`. Without a time the server uses its own clock.
A stop without `to` stays open until `resume`. Refused requests return 422 with `{"error":"..."}`.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/lines` | Viewer |
| GET | `/api/v1/tanks` | Viewer |
| GET | `/api/v1/runs/{lot}` | Viewer |
| POST | `/api/v1/runs/{lot}/counters` | Operator |
| POST | `/api/v1/runs/{lot}/checks` | Operator |
| POST | `/api/v1/runs/{lot}/stops` | Operator |
| POST | `/api/v1/runs/{lot}/resume` | Operator |
<!-- /endpoints -->

## Limits

- There is no driver for fillers, mixers, flow meters, checkweighers or control systems. Values are typed in, imported or sent through the API.
- The cleaning rules are a production aid. They do not prove that a line is free of an allergen. Validate your cleaning and your allergen plan with your food safety team and your authority.
- The application does not control valves or stop a line. It only refuses entries in its own records.
- One drink has one allergen field. Write several allergens into it in the same way for every drink, because the texts are compared as a whole.
- The Brix correction is for sugar syrup. For drinks with sweeteners use other tests and set wide Brix limits.
- The lowest mean fill is a setting for production. It does not replace the legal control of prepacked goods. In the EU start with Directive 76/211/EEC and your national law, and check the current version.
- Materials and packaging have no stock. Finished pallets leave the application when they are free.
- Entries of a run cannot be changed after they were saved. Counters can only rise.
- One server with one data folder. There is no synchronisation between sites.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
