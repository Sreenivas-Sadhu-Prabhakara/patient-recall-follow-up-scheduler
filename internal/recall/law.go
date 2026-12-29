package recall

import "time"

// DPDPMainDutiesFrom is the day the notice, consent and security duties of
// India's Digital Personal Data Protection Act, 2023 start under the DPDP
// Rules, 2025: eighteen months after the Rules were published in November
// 2025. Until then the Information Technology Act, 2000 (section 43A) and the
// 2011 sensitive personal data rules apply. Some sources give 14 May; the
// screens say "check current rules" beside it.
// Source: https://pib.gov.in/PressReleasePage.aspx?PRID=2190655 (PIB
// backgrounder), confirmed by search 29 December 2026.
var DPDPMainDutiesFrom = NewDate(2027, time.May, 13)
