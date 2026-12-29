FROM scratch
COPY qualify /qualify
USER 10001:10001
ENTRYPOINT ["/qualify", "-test.run=^TestGateway$", "-test.v", "-test.timeout=5m"]
