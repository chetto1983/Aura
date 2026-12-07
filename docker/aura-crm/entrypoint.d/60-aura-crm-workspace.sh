#!/bin/sh
# The Aura team workspace, ensured after 50-laravel-automations.sh has migrated. Only the
# container that migrates (AUTORUN_ENABLED=true, the web one) runs it; the worker and the
# scheduler start from the same image with AUTORUN_ENABLED=false. A failure stops the start:
# without the workspace every Aura token is refused.
if [ "${AUTORUN_ENABLED:-false}" != "true" ]; then
    exit 0
fi
php "${APP_BASE_DIR:-/var/www/html}/artisan" aura:ensure-workspace --no-interaction
