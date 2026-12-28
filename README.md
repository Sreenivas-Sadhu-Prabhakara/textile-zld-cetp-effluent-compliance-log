# Textile ZLD &amp; CETP Effluent Compliance Log

A free, single-binary **daily effluent register** for dye houses and processing units in CETP clusters. Flow, pH and TDS at every monitoring point, every day, against the limits in **your own Consent to Operate** — with a day that has no reading surfaced as **MISSING**, never as a clean day and never as nought discharge.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes no outbound network connection of any kind.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/).

## What it does

On a register kept under a Consent to Operate, **a missing day is itself the violation** — the finding that gets a dye house sealed overnight. So this tool is built the opposite way round from most registers, where an empty result quietly reads as "nothing to worry about".

- **Gaps are the headline.** A day with no reading is a red row, a red count and a named date in a red banner above the table. The summary counts them. Every gap gets its own line in the export reading `MISSING` / `NO READING RECORDED FOR THIS DAY`. Nothing is carried forward, nothing is inferred, and an absent day is never recorded as nought discharge — a plant that discharged nothing and a plant that nobody measured are different facts.
- **Late logging is permanent.** The recording time is taken from the machine's clock inside the save path; a recording time sent by a caller is discarded. The reading date is a separate, clearly-labelled field you assert. Any entry written after the reading date it claims is marked **logged late**, with the number of days, on the register and on every export. The mark cannot be removed.
- **Append-only, hash-chained.** There is no edit path and no delete path — not in the interface, not in the API, not in the domain package. A correction is a **new entry** that names the one it supersedes and says why; both stay in the register and in every export. Each entry hashes its own content together with the previous entry's hash, and `Verify` re-walks the chain and **names the entry** where it stops matching.
- **No verdict on an unchecked figure.** Every limit is typed in by you from your own consent document, with the reference and clause it came off. Until somebody confirms it against the paper, the tool gives **no verdict** against it — not "within limit", not "excursion". Changing a confirmed figure clears its confirmation.
- **Every finding is a sentence, not a flag.** It names the reading with its unit, the limit, the bound, the consent reference, the clause, and whether that limit is confirmed.
- **Exact decimals.** pH, flow and TDS are stored, compared and exported as exact decimals with the unit in the data model and in the interface — never binary floats. Values that cannot physically be readings (a pH outside the 0 to 14 scale, a negative flow or TDS) are refused rather than stored.

## Who it's for

Dyeing and processing houses in **Tirupur, Pali, Panipat, Surat** and other CETP-member clusters, and standalone units with their own effluent treatment plant — the operators where the person keeping the log is also the person running the plant.

## The named rules it implements

| Rule | Instrument | What this tool does with it |
| --- | --- | --- |
| Discharge of effluent is consented, and the consent carries conditions | **Water (Prevention and Control of Pollution) Act, 1974** | Named as the Act the consent is issued under. The tool implements none of its figures. |
| The unit's own limits — pH band, TDS ceiling, flow cap | **Consent to Operate**, issued by the State Pollution Control Board | The source of every limit. Each one is operator-entered with the consent reference and condition number, and is **unverified and structurally blocking** until confirmed. |
| A Consent to Operate stays valid **until cancelled**, with no renewal, from **27 January 2026**; a one-time fee covers 5 to 25 years | Consent guidelines under the Water Act 1974, **as amended by G.S.R. 63(E) of 23 January 2026** (the Air Act guidelines are amended alike by G.S.R. 62(E)) — <https://dste.py.gov.in/ppcc/pdf/Notification/Water%20Pollution%20(Grant,%20Refusal%2023.01.2026.pdf> (checked 22 December 2026) | A CTO can be recorded as *valid until cancelled*. A printed end date on or after that day that is still to come reads *days to printed date*, with a note to ask the Board, not as a countdown to a lapse. A printed end date that ran out **before** 27 January 2026 still reads as lapsed (the rule then in force). One on or after that day that has passed reads *printed date passed*: its limits still apply until the Board amends or cancels the consent, and the finding says to confirm with the Board, because the notification has no transitional clause. The date sits in `internal/effluent/limits.go` (`CTOUntilCancelledFrom`). Fee periods are tracked in the sibling consent tool, not here. |
| Zero liquid discharge conditions | **ZLD conditions** as imposed in the unit's own consent or by the CETP agreement | Recorded the same way, against the monitoring point they apply at. |
| The unit's hazardous waste authorisation | **Hazardous and Other Wastes (Management and Transboundary Movement) Rules, 2016** | Recorded only so a finding can cite the authorisation and so a lapsed one is visible. The returns themselves are a different tool. |

**This tool ships no numeric limit, no fee, no validity period and no penalty.** The pH band, the TDS ceiling, the daily flow cap and the ZLD conditions are conditions of each unit's own consent: set unit by unit, different between clusters and boards, different between a CETP member and a standalone unit, revised when the Board amends the consent. There is no national table to copy them from, and the two ways of guessing fail in opposite directions — a generous guess misses a real excursion, a strict guess floods the register until nobody reads it.

## The export layout is this tool's own

> **LAYOUT NOTICE: the columns this tool exports are its own working layout for a daily effluent register, not a prescribed form. Check them against what your State Pollution Control Board or CETP actually requires before presenting this as the unit's register.**

We could not source a single published column layout that every board and every CETP asks a member unit for; the daily register is normally kept in the format the inspecting officer or the CETP agreement asks for. The notice is printed on the **first line of every export**, above the data, so it cannot be separated from it, and the layout is defined in exactly one file — [`internal/effluent/export.go`](internal/effluent/export.go).

While any limit used is unconfirmed, or any day in the span has no reading, the file is stamped **`DRAFT — NOT FOR FILING`** in its heading block, with the reasons listed.

## Consent applications, Form V and the hazardous waste returns

A companion tool owns those, and this one deliberately does not reimplement them:

<https://sreenivas-sadhu-prabhakara.github.io/spcb-consent-cte-cto-form/>

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
git clone https://github.com/Sreenivas-Sadhu-Prabhakara/textile-zld-cetp-effluent-compliance-log.git
cd textile-zld-cetp-effluent-compliance-log
go build -o effluent-log .
./effluent-log
```

It prints the address to open — `http://127.0.0.1:20611` by default — and the path of the data file it is using. Both are flags:

```sh
./effluent-log -addr 127.0.0.1:20611 -data /path/to/your-register.json
```

Then:

1. Add your monitoring points, with the first day each one is logged from. Days before that are reported as *not required* rather than as gaps, so setting a point up today does not invent two years of violations.
2. Record your consent and authorisation references, with the validity printed on them.
3. Type in the conditions from your consent as limits, each with its reference and clause — then confirm each one with the document in front of you.
4. Log the day's readings. Leave a box empty for a parameter you did not measure; it is recorded as not measured, never as nought.
5. Read the register month by month, and export when you need the sheet.

### Tests

```sh
gofmt -l .      # no output
go vet ./...
go test ./...
```

## Where your data lives

One JSON file, at `./textile-zld-cetp-effluent-compliance-log-data.json` unless you point `-data` somewhere else. It is written atomically — a temporary file in the same directory, flushed, then renamed over the old one — with permissions `0600`, so it is readable by **the account that runs the tool and nobody else**. A file that will not parse is a hard error at startup rather than a quietly empty register. Nothing is uploaded, and no identifier or operator name appears in an export filename.

## Scope and accuracy — what it does NOT do

- **It ships no consented limit, fee, validity period or penalty.** Every figure is yours, carries its source, and gives no verdict until you confirm it.
- **It cannot know whether a reading is true.** It records what you type and when you typed it, and refuses values that cannot physically be readings.
- **It does not make anyone compliant, certified or eligible.** It is a register and an arithmetic check against figures you entered. No verdict in it is a finding by any authority.
- **It is not a consent application and not a returns filer.** See the companion tool above.
- **It does not remind, email, message or escalate.** It makes no outbound connection of any kind. The register is what it shows you when you open it.
- **It does not sync between devices.** One data file on one machine. Copy or back up the file yourself.
- **It cannot verify an entry written under a canonical form it does not know.** Such an entry is reported as *cannot be verified by this build* — never as a broken chain.

## Licence

MIT. See [LICENSE](LICENSE).
