# qemu-user für die Testläufe der ARM-Programme auf einem x86-Rechner (tools/test-sendspin-cpp.sh), wenn qemu-arm dort
# fehlt. Pakete aus Debian (apt prüft die Signaturen), Basis per Digest festgehalten wie die übrigen Bau-Images.
FROM debian:trixie@sha256:bfc36aecdece0387418759dba474aa856c026ca8087da3606b41b90ab0509c99
RUN apt-get update && apt-get install -y --no-install-recommends qemu-user && rm -rf /var/lib/apt/lists/*
