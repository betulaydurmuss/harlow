FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/harlow ./cmd/harlow

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/harlow /usr/local/bin/harlow
USER nonroot:nonroot
EXPOSE 8772
ENTRYPOINT ["/usr/local/bin/harlow"]
CMD ["serve", "-demo", "-addr", "0.0.0.0:8772", "-listen-any"]
