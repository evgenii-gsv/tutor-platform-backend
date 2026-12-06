FROM golang:1.27.4-bookworm AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
RUN go build -trimpath -o /out/tutor-api ./cmd/tutor-api \
    && go build -trimpath -o /out/goauth github.com/nazimdjebloun/go-auth/cmd/goauth

FROM alpine:3.24
COPY --from=build /out/ /usr/local/bin/
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["tutor-api"]
CMD ["serve"]
