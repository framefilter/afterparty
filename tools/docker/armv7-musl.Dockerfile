# Crosscompiler armv7 (musl, hardfloat) + make/perl für Invoke-Werkzeuge
FROM muslcc/x86_64:armv7l-linux-musleabihf@sha256:5fbdd56d00eae5a9d4d6fa7e9bf5a9c94d45c138550f5c1484efa5c67b2f965c AS tc
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
RUN apk add --no-cache make perl file bash autoconf automake libtool pkgconf wget
COPY --from=tc / /opt/tc
ENV PATH=/opt/tc/bin:$PATH
