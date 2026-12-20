# Relaticle, the team CRM, with Aura's identities signed in by Aura's own MCP token
# (docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md;
# docs/superpowers/plans/2026-12-05-crm-relaticle-serves-aura-identities.md).
#
# The published image, pinned by digest, with Aura's files laid over it: no Composer or npm
# build. Its labels name version 3.17.0 and revision 221ecac. Dependabot ignores it: it is held
# there until the CRM's Go rewrite (.github/dependabot.yml). aura.patch edits nineteen upstream
# files and is applied with no fuzz, so a bump by hand that moved them fails here, which is the
# signal to look. lang_parity.php fails it
# the same way when the bump's English outgrows the Italian in overlay/lang (Task 2). Upstream
# ships Italian since 3.15.2, so overlay/lang keeps only what upstream lacks or words differently.
#
# AGPLv3 §13: the corresponding source is the upstream revision above plus this directory.
# Built from the repository root, as compose.yaml, publish-aura-edge.yml and
# scripts/publish_images.sh build every image of Aura's own.
FROM ghcr.io/relaticle/relaticle:3.17.0@sha256:e7cc1b9ceef9e8d53a7dc09b6015badcafc098e4757d8a44499ddef3f8c82e44

# Debian's fixes reach the image only through a rebuild: the digest carries the packages of the day
# it was published (Trivy, 2026-12-05: 93 fixable HIGH in krb5, openssl, zstd and the like, none in
# the PHP vendor tree). A changed ARG re-runs every RUN after it, and the builders pass
# scripts/apt_week.sh, so apt runs once a week.
ARG APT_WEEK=""
USER root
RUN apt-get update && apt-get upgrade -y && rm -rf /var/lib/apt/lists/*

COPY --chmod=755 docker/aura-crm/entrypoint.d/60-aura-crm-workspace.sh /etc/entrypoint.d/60-aura-crm-workspace.sh
COPY --chown=www-data:www-data docker/aura-crm/overlay/ /var/www/html/
COPY --chown=www-data:www-data docker/aura-crm/aura.patch docker/aura-crm/lang_parity.php docker/aura-crm/lang_same_as_en.txt /tmp/

USER www-data
# --no-scripts: the post-autoload-dump scripts boot the app (package:discover, filament:upgrade),
# which needs the runtime environment; the base image already ran them.
RUN cd /var/www/html \
    && patch -p1 --forward --batch --fuzz=0 < /tmp/aura.patch \
    && rm /tmp/aura.patch \
    && php /tmp/lang_parity.php /var/www/html /tmp/lang_same_as_en.txt \
    && rm /tmp/lang_parity.php /tmp/lang_same_as_en.txt \
    && composer dump-autoload --optimize --no-dev --no-scripts --no-interaction
