FROM public.ecr.aws/lambda/provided:al2023 AS lambda

FROM debian:bookworm-slim AS runtime
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libvips42 \
    && rm -rf /var/lib/apt/lists/*
COPY --from=lambda /usr/local/bin/aws-lambda-rie /usr/local/bin/aws-lambda-rie

FROM runtime AS cgo
COPY --from=golang:1.27-bookworm /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
RUN apt-get update \
    && apt-get install -y --no-install-recommends gcc g++ git libvips-dev pkg-config \
    && rm -rf /var/lib/apt/lists/*

FROM cgo AS builder
RUN GOBIN=/usr/local/bin go install github.com/google/ko@v0.18.0
WORKDIR /workspace

FROM runtime AS apple-runtime
COPY lambda /ko-app/lambda
ENTRYPOINT ["/ko-app/lambda"]
