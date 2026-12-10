# Build information fixtures

Each `.blocks.gz` holds the 4 KiB blocks of one binary that `readGoBuild` asked for while reading its build
information, and no other (`gobuild_fixture_test.go` says the format). They come from one small program (`sample/`): a TCP
listener with no pprof, in module `example.com/noprof`, requiring `golang.org/x/sync v0.10.0`, built with

    CGO_ENABLED=0 GOTOOLCHAIN=go<version> go build -trimpath -o go<minor>-plain .
    CGO_ENABLED=0 GOTOOLCHAIN=go<version> go build -trimpath -ldflags='-s -w' -o go<minor>-stripped .

for Go 1.21.13, 1.22.12, 1.23.12, 1.24.11 and 1.25.6, then

    KT_GOBUILD_BINARIES=<the directory> go test -run TestGenerateGoBuildFixtures ./extras/runtimeinspect/
