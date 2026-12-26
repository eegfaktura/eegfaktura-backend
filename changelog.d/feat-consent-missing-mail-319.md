### Added
- **Member mail „Freigabe fehlt“ (`consent-missing`, platform#319):** when the grid operator rejects the registration
  of a metering point because the member did not confirm the data release in time (code 173) or refused it (172) – in
  ABLEHNUNG, ABBRUCH or ZUSTIMMUNG of EC_REQ_ONL/EC_REQ_OFF – the member gets a mail, the community in Cc, as with
  `zp-inactive`. The mail says that the metering point cannot take part as long as the data release is missing, with
  one reason sentence per code. It is always on and the fourth mail of the mail-text editor (default version 1). The
  mail is decided by the code the metering point is stored with: 173 together with a code about the community's data
  (e.g. 185) stores that code and sends no mail. Only a metering point whose own entry in the message carries 172/173
  gets it (a ZUSTIMMUNG also naming an approved point leaves that one out). No mail for a metering point that takes
  part (172/173 keep an ACTIVE one ACTIVE), for a rejection already recorded with the same code (a repeated message),
  for other codes (except 203, platform#322), or for a member without e-mail address. A failed mail becomes an error notification for the
  community, the rejection stays applied. The preview of each mail shows its own sample reason.
