FROM golang:1.24.5 AS builder

WORKDIR /go/src/app

ADD . .

RUN python3 scripts/build.py -o /minit

FROM busybox

COPY --from=builder /minit /minit

ENTRYPOINT ["/minit"]
