#!/bin/bash
# Starts CrowdSec for Fugu. FUGU_STRICT=true adds the listener for the strict profile.
set -e
COLLECTIONS="crowdsecurity/appsec-virtual-patching crowdsecurity/appsec-generic-rules"
if [ "$FUGU_STRICT" = true ]; then
  COLLECTIONS="$COLLECTIONS crowdsecurity/appsec-crs-inband"
  cp /fugu/strict.yaml /etc/crowdsec/acquis.d/strict.yaml
fi
export COLLECTIONS
# The online API would send alerts about visitors to CrowdSec.
export DISABLE_ONLINE_API=true
exec /bin/bash /docker_start.sh
