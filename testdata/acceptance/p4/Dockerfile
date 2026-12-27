ARG SSH_BASE=python:3.12-slim-bookworm
FROM ${SSH_BASE}
RUN apt-get -o Acquire::Retries=1 -o Acquire::http::Timeout=12 update && DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=1 -o Acquire::http::Timeout=12 install --no-install-recommends -y openssh-server git && rm -f /etc/ssh/ssh_host_* && mkdir -p /run/sshd && useradd -m -s /bin/bash ci && mkdir -p /srv/releases && chown ci:ci /srv/releases
