# AERB e-LORA Radiation Safety & TLD Dosimetry Register

Part of **Open MSME**, free and open-source tools for micro and small businesses in India and the Philippines.
Hub: https://sreenivas-sadhu-prabhakara.github.io/openmsme/

## What it does

A register for a diagnostic X-ray centre, kept on one machine:

- **X-ray units.** Each unit with its AERB e-LORA registration or licence number, issue date, and the expiry printed on the licence.
- **QA and repairs.** An append-only log per unit. The next QA test is due a set number of months after the last pass (24 by default). A repair dated after the last test, or a failed test, makes QA due now.
- **Radiation workers.** Name, TLD badge number, category (worker, or apprentice/trainee aged 16 to 18), the months they were monitored here, and a declared pregnancy.
- **TLD log.** Append-only entries for badge issued, badge sent back and dose report, per monitoring period. A dose report gives a dose in mSv (whole body, and skin, eye lens and extremity where reported), or below detection limit, or badge lost or not read. A correction is a new entry that names the entry it replaces and why; both stay in the log.
- **Dose against limits.** For each calendar year, the worker's totals against AERB's limits, the sliding five-year total, and the declared-pregnancy limit. Every total is derived by replaying the log.
- **Due board.** Licence expiries, QA due dates, document expiries, badges not issued or not sent back, months with no dose on record, and doses over a limit in the current or the previous calendar year (the last quarter's report arrives in the new year), worst first, in 90/60/30-day tiers.
- **Vault.** Layout approval, RSO certificate, type approval and other papers as PDF, JPEG or PNG. Files are stored beside the data file under their SHA-256, and re-hashed on every page load, so a missing or altered file is flagged.
- **Export and print.** A CSV of the whole TLD log, and print views of the board and the dose summary.

## Who it's for

Diagnostic X-ray, CT, mammography, dental, C-arm and bone-density centres in India, and their Radiation Safety Officers.

## The rules it implements

| Rule | Figure used | Source (checked) |
|---|---|---|
| Worker, effective dose | 20 mSv a year averaged over five consecutive years, sliding; 30 mSv in any one year | AERB order on dose limits, Ref. CH/AERB/ITSD/125/2011/1507 of 27 Apr 2011 (under rule 15, Atomic Energy (Radiation Protection) Rules 2004), restated in AERB safety guide AERB/RF/SG/XGE, Dec 2025, Appendix: https://aerb.gov.in/storage/uploads/documents/regdocTyjvJ.pdf (read 29 Dec 2026) |
| Worker, lens / skin / hands and feet | 150 / 500 / 500 mSv a year | same |
| Apprentice or trainee aged 16 to 18 | 6 mSv effective; 50 lens; 150 skin; 150 hands and feet, a year | same (over 18: worker limits) |
| Declared pregnancy | 1 mSv to the embryo/foetus for the rest of the pregnancy | same |
| Year | Calendar year for all limits | same ("Calendar year should be used for all prescribed dose limits") |
| QA interval | At least once in 2 years, and after repairs | AERB, Regulatory requirements for diagnostic radiology facilities (2017): https://aerb.gov.in/images/PDF/DiagnosticRadiology/3.4.1-Regulatory-requirements-for-diagnostic-radiology-facilities.pdf (law check of 22 Dec 2026) |
| Licence | Diagnostic X-ray units need an AERB licence for operation through e-LORA, displayed on site | https://aerb.gov.in/english/safety-in-medical-diagnostic-x-rays (law check of 22 Dec 2026) |
| Governing law | Atomic Energy (Radiation Protection) Rules 2004; SHANTI Act 2025 (assent 20 Dec 2025), rules in draft. Editable text | https://pib.gov.in/PressReleasePage.aspx?PRID=2220298 (law check of 22 Dec 2026) |
| Licence validity | **Not settled.** The tool takes the expiry printed on the licence and never computes one | no answer found |
| TLD monitoring period | **Not settled.** Your own setting (default 3 months); check it with your TLD service provider | no answer found |
| Reminder tiers | 90 / 60 / 30 days | the catalog entry |

The December 2025 guide is written for X-ray equipment used in research, education, inspection and analysis, not medical use. The limits are therefore cited as AERB's general limits. Every figure is editable under Settings, and each change goes to the change log. Until a named person confirms the limits, every dose verdict is stamped **DRAFT**, and changing any limit clears that confirmation.

## Install and run

Go 1.25 or later, standard library only.

```sh
go test ./...
go build
./aerb-elora-radiation-safety-tld -addr 127.0.0.1:8080 -data ./aerb-elora-radiation-safety-tld-data.json
```

Open the address it prints. The vault folder is `aerb-elora-radiation-safety-tld-data-vault/`, beside the data file. Back up the data file and the vault folder together.

## Scope and accuracy

What it will not do:

- **Treat missing data as nought.** A monitored month with no dose record, a period of the year that has not ended yet, a lost badge, an organ dose the badge does not report, or a five-year window that reaches back before monitoring started here: each makes the verdict **Cannot tell**, never "within the limit". A total over the limit is reported as over even when other records are missing.
- **Connect to anything.** It does not talk to e-LORA, AERB or a TLD service, and it makes no network calls at all.
- **Assess the dose to an embryo or foetus.** It sums the worker's whole-body badge readings as a stand-in, and counts in full any badge period that started before the declaration. This can overstate the dose but cannot understate it. The real assessment is the RSO's.
- **Decide which documents a unit needs.** "No layout approval in the vault" is a prompt, not a finding.
- **Follow a prescribed export layout.** The CSV export uses this tool's own column layout, not a form prescribed by AERB or any TLD service.
- **Prove the log untouched.** The logs are append-only through the tool, but the data file is plain JSON with no hash chain. Someone with access to the file could edit it. Only the vault files are hash-checked.
- **Use rules beyond the ones shown.** It knows only the rules and figures in the table above. It does not make a centre compliant, licensed or safe.

Who can read the data: the data file and the vault files are created with permission 0600, so only the user account that runs the tool can read them, plus anyone with administrator access to the machine and anyone holding a backup copy. They hold workers' names, badge numbers, doses and pregnancy dates. Exported file names carry no worker names.

Same-browser only: the interface is a page served by the local binary. Other devices on the network cannot use it unless you deliberately change `-addr`, and nothing syncs between machines.

## Licence

MIT. See `LICENSE`.
