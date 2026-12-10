# syntax=docker/dockerfile:1.10@sha256:865e5dd094beca432e8c0a1d5e1c465db5f998dca4e439981029b3b81fb39ed5
#
# kubetower-tools: what the Runtime Inspector's tool container runs beside a
# container whose image has no shell or no JDK. Three static binaries and
# their licences, nothing else: busybox (twelve applets), jattach and py-spy.
# Every file fetched is checked against the sha256 written here; the build has
# no network after the ADDs.
#
#   docker buildx build --platform linux/amd64,linux/arm64 --memory=1g tools/

ARG BUSYBOX=docker.io/library/busybox:1.37.0-musl@sha256:f6a95d611e0a8780fabdb2aec43e31275b2720dfefa3e41b16835bfc42454478

# busybox for the target platform: copied, never run, so no emulation.
FROM ${BUSYBOX} AS busybox

# Everything that runs, runs on the build platform: buildx then assembles any
# target platform without emulation.
FROM --platform=$BUILDPLATFORM ${BUSYBOX} AS fetch
ARG TARGETARCH
ADD --checksum=sha256:acd9e17f15749306be843df392063893e97bfecc5260eef73ee98f06e5cfe02f \
    https://github.com/jattach/jattach/releases/download/v2.2/jattach-linux-x64.tgz /dl/jattach-amd64.tgz
ADD --checksum=sha256:288ae5ed87ee7fe0e608c06db5a23a096a6217c9878ede53c4e33710bdcaab51 \
    https://github.com/jattach/jattach/releases/download/v2.2/jattach-linux-arm64.tgz /dl/jattach-arm64.tgz
ADD --checksum=sha256:286a9ab113d255ffc10bf7e7fe2ae78c82d0dedb95259888e72935cdbd8f41d2 \
    https://github.com/benfred/py-spy/releases/download/v0.4.4/py_spy-0.4.4-py2.py3-none-manylinux1_x86_64.manylinux_2_5_x86_64.whl /dl/py-spy-amd64.whl
ADD --checksum=sha256:a91503bfd625a8ebb304f02ebfe34dd8a5e9873043e6e39138d310840cec18cb \
    https://github.com/benfred/py-spy/releases/download/v0.4.4/py_spy-0.4.4-py2.py3-none-manylinux2014_aarch64.manylinux_2_17_aarch64.whl /dl/py-spy-arm64.whl
# busybox's corresponding source, shipped in the image (GPL-2.0 section 3(a)):
# the release tarball, and the build docker-library ran for this digest - its
# Dockerfile.builder, which writes the .config, and its three patches - at
# commit 5741ecc8d7d64c02eb40fecc9f3c3b1bc5cb07fc.
ARG BB_BUILD=https://raw.githubusercontent.com/docker-library/busybox/5741ecc8d7d64c02eb40fecc9f3c3b1bc5cb07fc
ADD --checksum=sha256:3311dff32e746499f4df0d5df04d7eb396382d7e108bb9250e7b519b837043a4 \
    https://busybox.net/downloads/busybox-1.37.0.tar.bz2 /src/busybox-1.37.0.tar.bz2
ADD --checksum=sha256:c1aaf7ad7b643e00c25c83878d06165ba0580cbda805cfa76eb2752e72f5cfef \
    ${BB_BUILD}/latest-1/musl/Dockerfile.builder /src/Dockerfile.builder
ADD --checksum=sha256:8451446ee0c7128f3eaca0322f113dadc11d1c05f616f6543a77908648f50785 \
    ${BB_BUILD}/.patches/no-cbq.patch /src/patches/no-cbq.patch
ADD --checksum=sha256:02a518720e0a3dc451fc005187a32cd4b06513f5d6e0cccc432fd9ad7728bc07 \
    ${BB_BUILD}/.patches/hackfix-to-disable-HW-acceleration-for-MD5-SHA1-on-x86-1.37.patch /src/patches/hackfix-to-disable-HW-acceleration-for-MD5-SHA1-on-x86-1.37.patch
ADD --checksum=sha256:9fc31a72297d1e8950ada8e88033daef684f5744a3b589a38597dbdcc1a7fd39 \
    ${BB_BUILD}/.patches/sha1_process_block64_shaNI-musl.patch /src/patches/sha1_process_block64_shaNI-musl.patch
# inferno, a crate py-spy links statically, is under CDDL-1.0: its source
# ships too, the crate as crates.io serves it.
ADD --checksum=sha256:90807d610575744524d9bdc69f3885d96f0e6c3354565b0828354a7ff2a262b8 \
    https://static.crates.io/crates/inferno/inferno-0.12.6.crate /src-inferno/inferno-0.12.6.crate
RUN set -eu; \
    case "$TARGETARCH" in amd64|arm64) ;; *) echo "no tools for $TARGETARCH" >&2; exit 1;; esac; \
    mkdir -p /out/bin /out/tmp; \
    tar -xzf "/dl/jattach-$TARGETARCH.tgz" -C /out/bin jattach; \
    unzip -p "/dl/py-spy-$TARGETARCH.whl" py_spy-0.4.4.data/scripts/py-spy > /out/bin/py-spy; \
    chmod 0555 /out/bin/jattach /out/bin/py-spy; \
    for a in sh cat dd grep id ls nice readlink rm sleep timeout wc; do ln -s busybox "/out/bin/$a"; done; \
    chmod 1777 /out/tmp; \
    mkdir -p /out-src/licenses/source; \
    cp -r /src /out-src/licenses/source/busybox; \
    cp -r /src-inferno /out-src/licenses/source/inferno; \
    find /out-src -type d -exec chmod 0555 {} +; \
    find /out-src -type f -exec chmod 0444 {} +

FROM scratch
COPY --from=fetch /out/ /
COPY --from=busybox --chmod=0555 /bin/busybox /bin/busybox
COPY licenses/ /licenses/
COPY --from=fetch /out-src/ /
COPY THIRD_PARTY_NOTICES.txt /licenses/THIRD_PARTY_NOTICES.txt
# Every licence the image is distributed under: busybox, jattach, py-spy and
# musl, and py-spy's crates, each under MIT where it offers MIT
# (/licenses/py-spy-crates.txt).
LABEL org.opencontainers.image.licenses="GPL-2.0-only AND Apache-2.0 AND MIT AND Zlib AND Unicode-3.0 AND CDDL-1.0" \
      org.thonicdev.kubetower-tools.busybox.source="/licenses/source/busybox/busybox-1.37.0.tar.bz2" \
      org.thonicdev.kubetower-tools.busybox.source.sha256="3311dff32e746499f4df0d5df04d7eb396382d7e108bb9250e7b519b837043a4" \
      org.thonicdev.kubetower-tools.inferno.source="/licenses/source/inferno/inferno-0.12.6.crate" \
      org.thonicdev.kubetower-tools.inferno.source.sha256="90807d610575744524d9bdc69f3885d96f0e6c3354565b0828354a7ff2a262b8" \
      org.thonicdev.kubetower-tools.busybox.build="https://github.com/docker-library/busybox/tree/5741ecc8d7d64c02eb40fecc9f3c3b1bc5cb07fc/latest-1/musl"
ENV PATH=/bin
USER 65532:65532
ENTRYPOINT ["/bin/sh"]
