### Fixed
- **Notification for a registration rejected as competing process** (platform#324): a rejection or abort with code 86
  restores the metering point as before, and the community now gets a notification with the grid operator's code
  (no longer silently, and not as code `0`, which means "already assigned").
