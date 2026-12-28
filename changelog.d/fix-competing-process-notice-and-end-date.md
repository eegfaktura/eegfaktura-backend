### Fixed
- **Notification for a registration rejected as competing process** (platform#324): a rejection or abort with code 86
  restores the metering point as before, and the community now gets a notification with the grid operator's code
  (no longer silently, and not as code `0`, which means "already assigned").
- **Dates after a revocation or an activation without date** (platform#117): a revocation (CCMI/CCMC), the grid
  operator's answer to a deregistration and the admin status `INACTIVE` now leave neither an empty end date nor an
  empty start date (entries still in `INIT` keep theirs as before). An activation without a date (confirmation in a
  community that is not online, admin status update) fills an empty start date with "registered since" (never after the
  end date) and an empty end date with `2999-12-31`; the confirm response carries these dates. Existing dates are not
  changed, and existing data is not corrected. **Effect for communities that are not online:** the metering points of
  newly confirmed members now appear in report and billing from "registered since" on.
