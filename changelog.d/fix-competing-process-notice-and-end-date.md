### Fixed
- **Notification for a registration rejected as competing process** (platform#324): a rejection or abort with code 86
  restores the metering point as before, and the community now gets a notification with the grid operator's code
  (no longer silently, and not as code `0`, which means "already assigned").
- **Dates after a revocation or an offline confirmation** (platform#117): a revocation (CCMI/CCMC) of an active metering
  point now sets the end date also when it was empty, and fills an empty start date; the grid operator's answer to a
  deregistration and the admin status `INACTIVE` fill the empty start date of an active metering point too. The
  confirmation of a member in a community that is not online fills an empty start date with the later of "registered
  since" and "member since" (never after the end date) and an empty end date with `2999-12-31`; the confirm response
  carries these dates. Existing dates stay (a revocation replaces the end date as before), and existing data is not
  corrected. **Effect for communities that are not online:** the metering points of newly confirmed members now appear
  in report and billing from that start date on.
- Not covered: the admin status `ACTIVE` without a date changes no date (as before), the admin status `INACTIVE` on a
  metering point that was never active still sets an end date without a start date, and so can the manual change of
  "inactive since".
