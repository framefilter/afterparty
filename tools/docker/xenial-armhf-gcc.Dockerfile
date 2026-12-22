# Wie xenial-armhf, zusätzlich der Host-C++-Compiler (gcc 5.4) zum Bauen eines neueren Cross-gcc gegen die glibc 2.23
# des Containers (tools/build-cross-gcc.sh).
FROM invoke-xenial-armhf
RUN apt-get update && apt-get install -y --no-install-recommends g++ m4 && rm -rf /var/lib/apt/lists/*
