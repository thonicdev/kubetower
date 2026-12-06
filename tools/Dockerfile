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
RUN set -eu; \
    case "$TARGETARCH" in amd64|arm64) ;; *) echo "no tools for $TARGETARCH" >&2; exit 1;; esac; \
    mkdir -p /out/bin /out/tmp; \
    tar -xzf "/dl/jattach-$TARGETARCH.tgz" -C /out/bin jattach; \
    unzip -p "/dl/py-spy-$TARGETARCH.whl" py_spy-0.4.4.data/scripts/py-spy > /out/bin/py-spy; \
    chmod 0555 /out/bin/jattach /out/bin/py-spy; \
    for a in sh cat dd grep id ls nice readlink rm sleep timeout wc; do ln -s busybox "/out/bin/$a"; done; \
    chmod 1777 /out/tmp

FROM scratch
COPY --from=fetch /out/ /
COPY --from=busybox --chmod=0555 /bin/busybox /bin/busybox
COPY licenses/ /licenses/
COPY THIRD_PARTY_NOTICES.txt /licenses/THIRD_PARTY_NOTICES.txt
ENV PATH=/bin
USER 65532:65532
ENTRYPOINT ["/bin/sh"]
