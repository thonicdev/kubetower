# kubetower-tools

The image the Runtime Inspector's tool container runs. Built by
`.github/workflows/tools-image.yml` from `Dockerfile`, for `linux/amd64` and
`linux/arm64`.

## What it holds, and nothing else

| Tool | Version | Licence |
|---|---|---|
| busybox (static, musl) | 1.38.0 | GPL-2.0-only, source in `/licenses/source/busybox/` |
| jattach | 2.2 | Apache-2.0 |
| py-spy | 0.4.4 | MIT; its crates under MIT where they offer it, else Zlib, Unicode-3.0 or CDDL-1.0 (`/licenses/py-spy-crates.txt`; inferno's source in `/licenses/source/inferno/`) |

**The set is fixed.** No other tool, binary, package or busybox applet is
added to this image. A change to its content is a change of one of these three
versions, made by hand.

## Changing a version

1. In `Dockerfile`, change the version in each URL of the tool, and for py-spy
   the `py_spy-<version>.data/scripts/py-spy` path in the `RUN`.
2. Put each new file's sha256 in its `ADD --checksum=sha256:…`
   (`curl -sL <url> | sha256sum`). A wrong sum fails the build at the `ADD`.
3. Update the table above, `THIRD_PARTY_NOTICES.txt`, and the files under
   `licenses/`:
   - busybox: the tarball, `Dockerfile.builder` and patches come from the
     docker-library commit that built the new digest, and the labels in
     `Dockerfile` name them.
   - py-spy: regenerate `licenses/py-spy-crates.txt` from the new wheel's SBOM
     (`py_spy-<version>.dist-info/sboms/py-spy.cyclonedx.json`), ship the
     source of every crate that offers no MIT and asks for it (inferno today),
     and keep the `org.opencontainers.image.licenses` label to every licence
     the image is then distributed under.
4. The `check` job builds both platforms, runs the tools on amd64, and lists
   every file of every layer and the binaries' sums.

Renovate moves the busybox image digest only; jattach and py-spy are never
bumped automatically.
