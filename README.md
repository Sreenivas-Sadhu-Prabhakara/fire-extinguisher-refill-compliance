# Fire Extinguisher Refill &amp; Compliance Tracker

A free, single-binary tool for fire-safety AMC contractors: every extinguisher on every client site, both of its due dates — **refill** and **hydrostatic pressure test** — rolled up per site, with renewal reminders you prepare and send yourself.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes **no outbound network connection of any kind**.

> **It ships no intervals. Not one, and not as an example.**
> Refill and pressure-test intervals are specified by standards. They differ by extinguishing medium and sometimes by capacity, they are not the same in India and the Philippines, and they are revised. You enter them from the edition of the standard you work to, and each line records which document and which edition you read it in.
>
> **An extinguisher with no interval configured reads "no interval set" — never "not due".** That is the single most important behaviour in this program, and it is tested explicitly.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

## What it does

**Two due dates per cylinder, tracked independently.** A refill and a pressure test run on different clocks. A unit whose refill is current and whose pressure test lapsed four years ago is an overdue unit, and the board says which track and by how many days.

**A verdict you can read back on paper.** Every due date names the interval applied, the edition of the standard it came out of, whether anybody has confirmed that figure, and the date it was counted from:

```
Every 60 months from commissioning on 2015-03-01 (never pressure-tested),
giving 2020-03-01. Interval read from IS 2190 (2024 edition), table 2,
confirmed by R. Kumar on 2026-12-15.
```

**Five answers, not two.** A unit is `overdue`, `due soon`, `in order`, `withdrawn` — or one of three states where this tool cannot give a due date at all, and says so:

| State | What it means |
|---|---|
| `no interval set` | Your interval table has no line covering this class, capacity and regime on this track. **Not** "not due". |
| `ambiguous interval` | Two or more lines cover it. The tool will not pick one. |
| `no basis date` | There is an interval, but no service, commissioning or manufacture date to count it from. |

Those three are counted as **their own visible category** in every site roll-up. They are never added to the number in order, and a site report that contains any of them is stamped **DRAFT — NOT FOR ISSUE** with the reasons listed.

**A service history that is evidence.** Append-only: no edit path, no delete path, in the interface or in the API. A correction is a new entry naming the one it supersedes; both stay visible for ever. The date you assert the work was done on and the moment the entry was written down are two separate fields, and the second comes from the machine's clock and cannot be set by a caller — so an entry asserting work in March and recorded in November says exactly that on its face.

**QR tagging with no server.** Every unit gets a printed tag, drawn by the tool's own QR encoder (Go standard library only — no dependency, no online generator). The tag carries the asset tag itself, `fxq1:EXT-0042`, not a web address: this tool runs on one machine and calls nothing, so a URL would point nowhere.

**Reminders prepared, never sent.** The tool writes the message from the site's roll-up and gives you a `wa.me` link and an `sms:` link you tap on your own phone, from your own number. A reminder reads *prepared, not sent* until you come back and say you sent it — your statement, recorded as yours, and not reversible.

**A capacity that is exact.** Ratings are held as integer thousandths of their unit with the unit beside them, so `4.5 kg` is `4500` and never `4.4999999999999996`, and a capacity band boundary falls where it is written. A band in kilograms never catches a unit rated in litres.

## Who it's for

Fire-safety **AMC contractors** and fire-protection firms in **India** and the **Philippines** who service other people's extinguishers under contract — the firms that look after a few hundred to a few thousand cylinders across dozens of client buildings, where a missed date is both a liability and a lost renewal. It is just as usable by a single facilities manager with forty extinguishers in one building.

## The named rules it implements

This tool implements **no interval, fee, certificate validity, clause number or penalty of its own**, in either market. The instruments below are real and are named because they are the ones a contractor in these markets works to — but every figure that comes out of them is yours to enter, and this tool asserts none of them.

| Named instrument | What this tool does with it |
|---|---|
| **IS 2190** (Indian Standard, selection, installation and maintenance of portable fire extinguishers) | Named as a standard a contractor reads intervals from. **No interval, clause or table from it is shipped.** You enter the figure and the edition you read it in. |
| **Fire NOC** (India) | Named as the Indian renewal cadence a contractor's work sits inside. No period, fee or validity asserted. |
| **Republic Act No. 9514, the Fire Code of the Philippines of 2008** | Named as the Philippine instrument. No clause, interval, fee or penalty quoted. |
| **FSIC** (Fire Safety Inspection Certificate) | Named as the Philippine certificate a client's business permit depends on. This tool does not issue one, apply for one, or state its validity. |
| **BFP** (Bureau of Fire Protection) | Named as the Philippine issuing authority. No connection to any BFP system exists here. |
| **Regime separation (IN / PH)** | Enforced structurally: an interval filed under one regime can never be applied to a site in the other, and a verdict that would require crossing them reads `no interval set`. |

Every interval line you enter **must** carry a standard and an edition — a figure with no source is refused — and is carried through every verdict as **unverified** until somebody confirms it against that document, by name.

## Install &amp; run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o fire-extinguisher-refill-compliance .
./fire-extinguisher-refill-compliance

# or run it straight from the source directory
go run .

# choose a different port or data file
./fire-extinguisher-refill-compliance -addr 127.0.0.1:8137 -data ~/extinguishers.json

# the checks
gofmt -l .
go vet ./...
go test ./...
```

Then open `http://127.0.0.1:8080/`. It binds to the loopback address, so it is not reachable from your network unless you deliberately change `-addr`.

**Start here:** add a client site (with its regime), then its extinguishers, then fill in the **interval table** from the standard you work to. Until the table covers a unit, that unit reads `no interval set` — which is the tool working correctly, not a bug.

## Scope and accuracy — what it does NOT do

- **It states no interval.** Not for water, foam, dry powder, CO2, clean agent or wet chemical; not for India and not for the Philippines; not even as an example file, because operators copy the numbers out of example files and ship them. The interface and the CSV export show the *shape* the table has to be filled in with instead.
- **It invents no clause number, fee, certificate validity or penalty.** IS 2190, RA 9514, FSIC and BFP are named as the real instruments they are. Nothing is quoted from any of them.
- **It is not a certificate, a form or a return.** Every sheet it writes — the site compliance report, the asset register, the service history, the interval-table shape — carries **`THIS TOOL'S OWN WORKING LAYOUT`** and the full disclosure in the first lines of the file itself. The field layout of a prescribed service report, inspection tag or certificate of compliance is set by the authority that requires it; this tool does not reproduce any of them and does not know what they are. Check any sheet against the current prescribed form before filing it. All four layouts live in exactly one file, [`internal/fireext/report.go`](internal/fireext/report.go).
- **Append-only is not tamper-evident, and this tool does not claim to be.** There is no edit and no delete path for a service entry in this program. The data file is a file on your machine: anybody who can open it in a text editor can change it. If you need a record that can be *shown* not to have been altered, this is not that tool.
- **It does not decide how many extinguishers a building needs**, where they must be mounted, what class they must be, or whether anybody is compliant with anything. A due date here is arithmetic on an interval you recorded, from a date your records assert.
- **It knows only what you typed in.** A cylinder that is not on the register cannot appear on the board, and a date typed wrongly stays wrong.
- **The QR encoder has not been checked against a physical scanner.** Its tables are verified in `internal/qr/qr_test.go` against published reference data — the Reed–Solomon vector for `HELLO WORLD` at 1-M, the ISO/IEC 18004 Annex C format words, the Annex D version word, the alignment-pattern positions and the level-M capacity table — and the symbol's finder, timing and format regions are read back and checked. No printed tag has been put in front of a real scanner during development. Print one and scan it before you tag three hundred cylinders.
- **It sends nothing.** No SMS gateway, no WhatsApp API, no mail server, no telemetry, no update check, no third-party script or font, and no connection to any fire service or municipal system.

## Where your data lives, and who can read it

One JSON file at the path given by `-data`, printed when the tool starts and shown in the interface. It holds your client sites, their addresses and contact numbers, your asset register, your interval table, the whole service history and your prepared reminders.

It is written with **owner-only permissions (0600)** and written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had. **Only the user account that runs the tool can read it**, plus anyone with administrative access to that machine or to a backup of it. Back it up by copying that one file.

No certificate, photograph or report is ever uploaded or stored. Each service entry holds a *reference* to your own paperwork — a job number in your own words. Download filenames carry your own site codes and asset tags and never a client name, address or phone number.

A data file that will not parse **stops the tool with an explanation**. It is never loaded as an empty register, because an empty register reads as a contractor with no extinguishers to worry about.

## Layout

```
main.go                      flags, embedded UI, loopback listener
server.go                    stdlib net/http JSON API — no PUT or DELETE on /api/service
store.go                     one local JSON file, atomic owner-only write
internal/fireext/
  date.go                    calendar days, month-end clamping, leap years
  assets.go                  regimes, extinguisher classes, exact capacities, sites, units, QR payload
  intervals.go               the user-populated interval table and its required shape
  history.go                 the append-only service log and the state replayed from it
  due.go                     THE ENGINE — the verdict, and the order its answers come in
  rollup.go                  per-site counts, with "cannot say" as its own category
  reminders.go               prepared messages, wa.me / sms: links, prepared vs sent
  register.go                the aggregate
  report.go                  THE ONE FILE holding every layout this tool emits
internal/qr/                 stdlib QR encoder (ISO/IEC 18004), shared with two sibling tools
web/                         the local interface
docs/                        the GitHub Pages explainer
```

## Licence

MIT. See [LICENSE](LICENSE).
