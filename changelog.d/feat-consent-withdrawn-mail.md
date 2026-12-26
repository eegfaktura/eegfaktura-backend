### Added
- **Mail „Freigabe fehlt“ also when the member withdraws the consent during the registration** (platform#322): ABBRUCH of
  EC_REQ_ONL/EC_REQ_OFF with code 203 sends the member mail `consent-missing` (platform#319) with its own reason
  sentence, the community in Cc. Same rules as for 172/173: no mail for a metering point that takes part, for a
  repeated message, or for a member without e-mail address. An abort with 204 (no stable communication) sends none.
  A rejection (ABLEHNUNG) with 203, which the process description does not provide for, would send the mail as well.
