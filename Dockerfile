# Reproducible verification image for the SDK. Building the final artifact
# executes the exact gates in scripts/verify.sh — formatting, vet, unit tests,
# race-detector tests, the coverage minimum, cross-compilation, examples,
# Staticcheck, and govulncheck — in a pristine container with no cloud
# credentials. scripts/verify.sh is the single source of truth shared by
# local development, CI, the release workflow, and this image.
FROM golang:1.26.11-bookworm@sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52 AS verify

WORKDIR /src
COPY go.mod ./
COPY . .

RUN ./scripts/verify.sh

FROM scratch AS verification-artifact
COPY --from=verify /src/cover.out /coverage.out
