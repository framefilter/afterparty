# Rust-Crossbuild für den Invoke: armv7 musl, statisch. C-Crosscompiler aus muslcc unter
# /opt/tc (nicht im PATH, damit Build-Skripte den Host-gcc nehmen).
FROM muslcc/x86_64:armv7l-linux-musleabihf@sha256:5fbdd56d00eae5a9d4d6fa7e9bf5a9c94d45c138550f5c1484efa5c67b2f965c AS tc
FROM rust:1-bookworm@sha256:348bbd81d9ca743b08e1093f830fb4c0460cedbf34e99689bb8f68872a33efd8
RUN apt-get update && apt-get install -y --no-install-recommends cmake clang pkg-config file && rm -rf /var/lib/apt/lists/* \
 && rustup target add armv7-unknown-linux-musleabihf
COPY --from=tc / /opt/tc
ENV CARGO_TARGET_ARMV7_UNKNOWN_LINUX_MUSLEABIHF_LINKER=/opt/tc/bin/gcc \
    CC_armv7_unknown_linux_musleabihf=/opt/tc/bin/gcc \
    AR_armv7_unknown_linux_musleabihf=/opt/tc/bin/ar \
    CFLAGS_armv7_unknown_linux_musleabihf="-march=armv7-a -mfpu=neon -mfloat-abi=hard"
