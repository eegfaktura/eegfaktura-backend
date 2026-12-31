### Fixed
- **Deregistration of a metering point: the end of the data release is checked** (platform#327). It must lie between the
  current day and the 30th working day after it (market rule CM_REV_SP); otherwise `POST /meteringpoint/{pid}/revokemeters`
  answers 400 with code 5014 and a German text, and nothing is sent. Before, any date went to the grid operator, which
  could reject it (code 82). Only for online communities; for others nothing is sent anyway.
