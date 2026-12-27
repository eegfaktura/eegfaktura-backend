### Security
- **Go 1.26.11** (GO-2026-6859, `net/http` server crash in a `MaxBytesReader` race): the build image (`golang:1.26.11`),
  CI (`GO_VERSION`) and `go.mod` (`toolchain go1.26.11`; the `go 1.26.0` directive is unchanged) move from 1.26.10 to
  1.26.11 (released 2026-11-02).
