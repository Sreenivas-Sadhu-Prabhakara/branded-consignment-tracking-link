# Branded Consignment Tracking Link

A "track your shipment" page for every LR (lorry receipt), under the small transporter's own name. You book the consignment note and send the customer a link. The driver updates it with one tap or a WhatsApp reply, and the customer sees a clean timeline with an expected delivery date instead of calling the office.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, a set of free, open-source tools for micro and small businesses in India and the Philippines.

Explainer: https://sreenivas-sadhu-prabhakara.github.io/branded-consignment-tracking-link/

## What it does

- **Books serially numbered consignment notes.** Each booking gets the next number, such as `LR/2026-27/0042`. The series restarts on 1 April (financial year), on 1 January, or never. You can also type a number from a pre-printed LR book. The form records consignor, consignee, vehicle registration, goods, packages and weight, origin and destination, who pays GST on the freight, the e-way bill number (IN) and the BIR delivery receipt number (PH). Each note can be printed.
- **Makes two unguessable links per consignment.** Each is 120 random bits.
  - The customer's **tracking page** has a status headline, a five-step progress bar, the expected date with its basis, the timeline, and call and WhatsApp buttons for the office. It shows only the consignee's first name and initials, and no phone numbers, tax IDs, e-way bill, invoice or driver details.
  - The driver's **update page** has big buttons for the statuses that can come next, plus place, kilometres left, expected date and note.
  - You can replace either link, and the old one stops working.
- **Reads WhatsApp replies.** A reply looks like `42 2 Nashik 240km`, or `42 hub Bhiwandi eta 12/12`, or `42 6 Kasara ghat - landslide`. You can paste copied messages or a whole exported chat. Each update is applied with the time it was sent. Chat is skipped, errors are explained line by line, and re-pasted messages are not doubled.
- **Keeps the journey forward-only.** A consignment cannot go back from in transit to picked up. A hold needs a reason, which the customer sees. Nothing is accepted after delivery, return or cancellation. Updates must arrive in time order.
- **Estimates delivery and shows its basis.** In order of precedence: a date sent with the latest update; kilometres left at your fleet's km a day; the date promised at booking; the route distance from pickup.
- **Flags what needs a call.** The office board puts first anything past its expected date, later than promised, on hold, or on the road with no update for N hours.
- **Audits the number series.** Cancelled LRs keep their number, and missing numbers are listed.
- **Exports CSV** of the whole book, with spreadsheet formula injection escaped.

## Who it's for

Small transporters, fleet owners, 3PLs, parcel and part-load operators, and household movers in India and the Philippines. These are businesses whose customers expect the tracking that big logistics companies offer, but which have no IT team and no budget for a platform.

## The named rules it implements

| Rule or document | Market | What the tool does |
|---|---|---|
| GTA consignment note. GST on goods transport agency services is under Notification No. 11/2017-Central Tax (Rate), with reverse charge under No. 13/2017-Central Tax (Rate), both amended since. *Check current rules.* | IN | Serially numbered notes carrying consignor, consignee, vehicle registration number, goods, origin, destination and who is liable to pay tax on the freight. Warns when the vehicle or tax payer is missing. Prints the note. |
| E-way bill, Rule 138 of the CGST Rules, 2017. The number has 12 digits up to 31 December 2026; [GSTN advisory 687 of 4 November 2026](https://www.caalley.com/gst26/gst_advisory1104.pdf) proposes 14 from 1 January 2027. | IN | Records the number against the LR. Accepts 12 or 14 digits on any date, because older bills can still be running, and warns about anything else without blocking the booking. Does not generate or validate e-way bills. |
| BIR delivery receipt. Under the Ease of Paying Taxes Act (RA 11976) a delivery receipt is a supplementary document to the invoice. *Check current BIR rules.* | PH | Records your BIR-registered DR number as a reference on the waybill. Does not issue receipts. |
| Digital Personal Data Protection Act, 2023 (IN); Data Privacy Act of 2012, RA 10173 (PH) | both | Data minimisation on the public page, unguessable and replaceable links, and an owner-only local data file. This is good practice, not a compliance claim. |

## Install and run

You need Go 1.25 or later. The tool uses only the standard library.

```sh
go build -o branded-consignment-tracking-link .

# office only: booking, board, WhatsApp inbox, settings
./branded-consignment-tracking-link -addr 127.0.0.1:8080

# plus the customer and driver pages on a second port
./branded-consignment-tracking-link -addr 127.0.0.1:8080 -public-addr 0.0.0.0:8081 -data ~/lr-book.json

# checks
gofmt -l . && go vet ./... && go test ./...
```

| flag | default | meaning |
|---|---|---|
| `-addr` | `127.0.0.1:8080` | office interface and API; keep it on loopback |
| `-public-addr` | *(off)* | serves only `/t/{token}`, `/u/{token}`, `/brand.css` and `/assets/`; everything else is 404 |
| `-data` | `./branded-consignment-tracking-link-data.json` | the consignment book |

Before customers can open their links, the public port has to be reachable from the internet, for example on a small server or behind a reverse proxy with HTTPS. Set that address under **Settings → Public address** so the links you send point at it.

Layout: `internal/track/` holds the pure domain logic (numbering, journey rules, ETA, reply parser, public view, CSV) with its tests. `server.go`, `store.go` and `main.go` are the HTTP wiring and the atomic JSON store. The office UI is in `web/`, the server-rendered public pages are in `tpl/`, and the GitHub Pages explainer is in `docs/`.

## Scope and accuracy (what it does NOT do)

- **No GPS.** Location is whatever the driver or office reports.
- **No WhatsApp API connection.** Outgoing messages are `wa.me` click-to-chat links that open on your own phone. Incoming replies are pasted into the inbox. The tool makes no outbound network call of any kind. A WhatsApp Business API webhook is deliberately not built: it needs a Meta business account and a server reachable by Meta, and replies would be accepted from any sender.
- **No check on who sent a reply.** Any pasted line with a valid LR is applied, and the WhatsApp sender's name is recorded but not matched to the assigned driver. Paste only from your drivers' chats.
- **Not proof of delivery.** "Received by" is what the driver typed, not a signature, photo or OTP.
- **No freight pricing, invoicing, GST computation, e-way bill generation or BIR receipt issuance.**
- **The 300 km a day ETA figure is this tool's planning default, not a regulatory number.** Set your own fleet's figure. Short dates in replies are read day-first in India and month-first in the Philippines.
- **Weight is in whole kilograms.** There are no money fields, so no currency arithmetic.
- **Tax rules change often.** Confirm the current GTA rate and reverse-charge position, e-way bill rules and BIR receipt requirements with your tax adviser before relying on a printed note.
- **The office page has no login.** It assumes a single office user on a loopback address. If you bind `-addr` to a network address, anyone who can reach it can edit the book, and the tool warns at startup.

## License

MIT. See [LICENSE](LICENSE).
