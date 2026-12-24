# SPDX-FileCopyrightText: 2026 SUSE LLC
#
# SPDX-License-Identifier: Apache-2.0

FROM registry.opensuse.org/opensuse/tumbleweed:latest

ENV PRE_COMMIT_HOME=/opt/pre-commit
COPY .pre-commit-config.yaml /tmp/pc/.pre-commit-config.yaml

RUN set -euo pipefail; \
    curl -o uyuni-tools.gpg https://build.opensuse.org/projects/systemsmanagement:Uyuni:Utils/signing_keys/download?kind=gpg && \
    rpm --import uyuni-tools.gpg && \
    zypper ar https://download.opensuse.org/repositories/systemsmanagement:/Uyuni:/Utils/openSUSE_Tumbleweed/ uyuni-utils && \
    zypper -n in \
        awk \
        bash-completion \
        curl \
        gettext-tools \
        git-core \
        go1.25 \
        go1.25-doc \
        gpg2 \
        grep \
        less \
        neovim \
        openssh \
        python313 \
        python313-pre-commit \
        sed \
        uyuni-releng-tools \
        util-linux && \
    # Install golangci-lint
    curl --proto "=https" --tlsv1.2 -sSfL https://github.com/golangci/golangci-lint/releases/download/v2.7.1/golangci-lint-2.7.1-linux-amd64.tar.gz | tar -xz && \
    mv golangci-lint-2.7.1-linux-amd64/golangci-lint /usr/local/bin/ && \
    rm -rf golangci-lint-2.7.1-linux-amd64 && \
    # Pre-populate the pre-commit hook environments so that they are available offline.
    # This needs to be outside of any volume mounted by the devcontainer.
    cd /tmp/pc && git init -q . && \
    pre-commit install-hooks && \
    rm -rf /tmp/pc && \
    # Cleanup the image
    zypper -n clean -a; \
    rm -rf {/target,}/var/log/{alternatives.log,lastlog,tallylog,zypper.log,zypp/history,YaST2}
