### Security
- **`github.com/klauspost/compress` 1.18.7 → 1.20.5** (GHSA-fpmh-frq8-7rj8, CVE-2026-116591: panic while decompressing a
  crafted zstd frame, fixed in 1.20.2). Only the database tests use it (testcontainers); it is not part of the service.
