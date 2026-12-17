FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/nuptials ./src

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/nuptials /nuptials
# 0.0.0.0 inside the container only; compose publishes no host port.
ENV ADDR=0.0.0.0:4321
EXPOSE 4321
ENTRYPOINT ["/nuptials"]
