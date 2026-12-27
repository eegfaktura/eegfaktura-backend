### Fixed
- **Codes 182 and 183 in the grid operator's answer no longer reject the metering point** (platform#276): in ANTWORT of
  EC_REQ_ONL/EC_REQ_OFF, 182 (no remotely readable meter yet) and 183 (sum of the allocation keys above 100 %) are only
  hints, the grid operator continues the registration (EC_REQ_ONL version 3). The metering point is now PENDING instead of
  INVALID and the member gets the mail asking for the data release, as with code 99. In a message with several metering
  points each one is decided by its own codes. A rejection (ABLEHNUNG) with 183 is unchanged.

### Changed (contract with eegfaktura-web)
- The `statusCode` of a PENDING metering point is the hint (182/183), otherwise 99; until now a code of an earlier
  registration remained. eegfaktura-web shows the hint next to the status.
