# Patient Recall & Follow-up Scheduler

A free, single-binary recall list for a solo GP or paediatric clinic in India or the Philippines. Tag each patient with the day they are due back and why. On that day the tool **prepares** the reminder as a WhatsApp, SMS or call link for the person at the desk to send from their own phone, and from the next day it keeps the patient on a **missed-recall worklist** until a visit, a new date or a cancellation is recorded.

It runs on your own machine, serves a small web interface from the binary, and keeps everything in one local JSON file. It makes **no outbound network call of any kind**: there is no messaging gateway in this program.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/), free and open-source tools for micro and small businesses in India and the Philippines.

## What it does

- **Recalls.** A patient, a kind of visit (follow-up, check-up, test, vaccination, other), a reason for the clinic's own eyes, and the due date. The date can be worked out as "N days, weeks or months from a date". Months clamp to the end of a shorter month: 30 Nov + 3 months is 28 Feb, not 2 March.
- **Due today.** Each recall due today, with a *Prepare* button for every channel the patient agreed to. Preparing writes the message and gives a `wa.me`, `sms:` or `tel:` link. **It does not send anything.** The recall reads "prepared, not ticked sent" until someone ticks *I sent it*.
- **Missed recalls.** Every open recall whose due day has passed with no visit recorded, most overdue first. There is **no grace period**: a patient is on this list from the day after they were due. A reminder sent does not take anyone off it; only a recorded visit, a new date or a cancellation does. Print it, or download `missed-recalls.csv` as a call list.
- **Coming up.** Open recalls due in the next 14 days (your setting).
- **History.** Each recall keeps an append-only history (prepared, sent, came in, moved, cancelled, reopened), with the day the clinic says it happened and the time it was typed in. A mistaken "came in" is undone by *Reopen* with a reason; the mistake stays visible.
- **Look-alikes.** "Asha Rao" and "asha  rao.", or the same phone written two ways, are caught when a patient is added and shown beside every recall row they affect. A shared phone is normal for siblings, so it is shown, never merged.

## Who it's for

Single-doctor GP and paediatric clinics in **India** and the **Philippines**, where the doctor or one assistant handles the follow-ups and nobody has time to go through the appointment book every morning.

## The named rules it implements

| What it bears on | Instrument | What the tool does | Source, checked |
| --- | --- | --- | --- |
| Health information is *sensitive personal information* | **Data Privacy Act of 2012 (Republic Act No. 10173)**, s. 3 | Keeps it on one machine, file mode 0600, no network | RA 10173 text (Official Gazette); not re-fetched for this build |
| Processing sensitive personal information is prohibited except in listed cases, the first being consent given before processing | **RA 10173**, s. 13 | No link is prepared on a channel without a recorded grant for that channel on or before the day | as above |
| Medical records and health conditions are sensitive personal data | **Information Technology Act, 2000, s. 43A** and the **IT (Reasonable Security Practices and Procedures and Sensitive Personal Data or Information) Rules, 2011** (India) | Same handling; applies until the DPDP duties below start | widely published; not re-fetched |
| Notice with or before consent; consent free, specific, informed; withdrawal as easy as giving; erasure; verifiable parental consent for a child (s. 9) | **Digital Personal Data Protection Act, 2023** and **DPDP Rules, 2025** (India) | Notice date required and no later than consent; per-channel consent; withdrawal log; erase with confirmation; "given by" records a parent or guardian | Main duties from **13 May 2027**, 18 months after the Rules were published (some sources say 14 May; **check current rules**). [PIB backgrounder](https://pib.gov.in/PressReleasePage.aspx?PRID=2190655), search checked 29 Dec 2026. The date is one constant, `DPDPMainDutiesFrom` in `internal/recall/law.go` |

No rate, fee, deadline or form number is used anywhere in this tool. Every figure is the clinic's own:

| Figure | Default | Basis |
| --- | --- | --- |
| Coming-up window | 14 days | This tool's own convention, editable |
| Missed after | the day after the due date, no grace | This tool's own choice, so nobody is unlisted |
| Dialling code for a local number | 91 India, 63 Philippines | Country setting |
| Vaccine schedules, test intervals, follow-up intervals | **none shipped** | The doctor decides; see the Immunization Due-Date Tracker for schedules |

## Install and run

One binary, standard library only. With Go 1.25 or later:

```sh
go build -o patient-recall .
./patient-recall                      # http://127.0.0.1:8080/
./patient-recall -addr 127.0.0.1:8137 -data ~/clinic/recalls.json
go test ./...
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Loopback only, so the tool is not reachable from your network |
| `-data` | `./patient-recall-follow-up-scheduler-data.json` | The one data file |

Start on **Settings & data**: the clinic's name (every message says who it is from; nothing is prepared without it) and booking phone. Add a patient, record consent, add a recall.

## Where the data is, and who can read it

One JSON file named by `-data`, written atomically (temporary file, then rename) with mode **0600**. An empty, cut-off or unreadable file is refused at start-up with a message; it is never opened as an empty register. A write that fails leaves memory and disk unchanged.

Who can read it: **the user account that runs the tool; anyone with administrator or root access to the machine; anyone who gets a copy or backup of the file** (a cloud-sync folder, a USB stick); and, while the tool is running, **anyone using this machine who opens its address**, because the page has no login. Nobody else, and nothing over a network.

- The terminal prints the address and the file path, nothing about any patient. There is no request log.
- The CSV has a fixed name, `missed-recalls.csv`. It holds names and phones, because a call list needs them. It leaves out the clinical reason.
- Messages carry the clinic name, the patient's first name, the kind of visit and the date. **Never the reason.**
- Writes from another website open in the same browser are refused (Origin check, JSON only), and so is any request that reaches the tool by a site name instead of its address (a DNS-rebinding guard).
- There is no sync. Two computers have two separate files.

## Scope and accuracy: what it does not do

- **It sends nothing.** "Sent" is a tick by a person, and it can only be ticked for a message that was prepared here, on a channel the consent covered.
- **It knows only what is typed in.** A visit nobody records leaves the patient on the missed list. A recall nobody typed in appears nowhere, and an empty list says how many open recalls there are in all.
- **Phone numbers.** A local number must look like a mobile (India: 10 digits starting 6 to 9; Philippines: 10 digits starting 9, with or without the leading 0). Anything else must be written with + and the country code. An Indian city landline written with its 0 (080 2345 6789) has exactly a mobile's shape and **cannot be detected**; the number is shown beside every link. Changing the country setting is refused while any number is written in local form.
- **"Today"** is this computer's clock and time zone, read on every request. A wrong system clock gives wrong lists.
- **No vaccine schedule, no clinical intervals, no medical advice.** Not a medical record and not an EMR.
- **Kind and reason cannot be edited** once a recall is set; cancel it (with a reason) and add a new one. The due date is changed by *Move to a new date*, which keeps the history and invalidates a reminder sent about the old date.
- It does not write consent wording, and it does not make anyone compliant with RA 10173, the IT Act or the DPDP Act.

MIT licensed.
