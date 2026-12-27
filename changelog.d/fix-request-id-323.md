### Changed
- **Every request to eda-xp carries an id of its own** (platform#323, contract with eegfaktura-eda-xp): the existing field
  `requestId` on `eda/request` is now filled. eda-xp uses it to skip a request the broker delivers a second time after a
  lost connection, which would otherwise reach the grid operator twice. Older eda-xp versions ignore the value; the
  request id the grid operator sees is still set by eda-xp. The order of the rollout does not matter.
