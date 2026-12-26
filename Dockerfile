FROM golang:1.27 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=1 go build -o /modern-acs .
FROM debian:bookworm-slim
COPY --from=build /modern-acs /modern-acs
COPY www /www
EXPOSE 8080
CMD ["/modern-acs"]
