# The release workflow (gorelease.BinaryRelease with Image) builds dist/selfupdate-linux-amd64 first; the image only
# packages that same binary, so the image and the signed release hold one build.
FROM alpine:3.21
RUN apk add --no-cache ca-certificates docker-cli docker-cli-compose
COPY dist/selfupdate-linux-amd64 /usr/local/bin/selfupdate
ENTRYPOINT ["/usr/local/bin/selfupdate"]
