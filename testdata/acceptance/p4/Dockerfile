FROM debian:bookworm-slim AS ssh
RUN apt-get -o Acquire::Retries=1 -o Acquire::http::Timeout=12 update && \
    DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=1 -o Acquire::http::Timeout=12 install --no-install-recommends -y openssh-server git && \
    rm -f /etc/ssh/ssh_host_* && mkdir -p /run/sshd && useradd -m -s /bin/bash ci && \
    mkdir -p /srv/releases && chown ci:ci /srv/releases && \
    ! command -v python && ! command -v python3 && ! command -v go

# No systemd service manager runs in the log fixture. A test-only importer
# writes synthetic records into a fresh private journal for real journalctl.
FROM ssh AS journal
RUN DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=1 -o Acquire::http::Timeout=12 install --no-install-recommends -y systemd-journal-remote && \
    command -v journalctl && test -x /lib/systemd/systemd-journal-remote && \
    ! command -v python && ! command -v python3 && ! command -v go

FROM ssh AS pilot
