### Fixed
- **Notification for a registration rejected as competing process** (platform#324): a rejection or abort with code 86
  restores the metering point as before, and the community now gets a notification with the grid operator's code
  (no longer silently, and not as code `0`, which means "already assigned").
- **End date after a revocation or an activation without date** (platform#117): a revocation by grid operator or
  member (CCMI/CCMC) now sets the end date also when it was empty (entries still in `INIT` stay without). An activation
  without a date (confirmation in a community that is not online, admin status update) sets the open end `2999-12-31`
  when the end date is empty; existing dates are not changed, and existing data is not corrected.
