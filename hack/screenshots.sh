#!/usr/bin/env bash
# Takes the website's screenshots: runs scry on simulated clusters in xterm, on a
# virtual display, and saves the window as it is. Never redraw or recolour them.
#
#   make screenshots     (needs xterm, Xvfb, xdotool, ImageMagick and the JetBrains Mono font)
set -euo pipefail
cd "$(dirname "$0")/.."

tmp=$(mktemp -d)
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$tmp"' EXIT
go build -o "$tmp/fleetlab" ./hack/fleetlab

# shoot DISPLAY NAME COLUMNSxROWS PROFILE RESOURCE [SKIN [COMMAND]]
# RESOURCE is the view to start on. COMMAND is typed once it shows.
shoot() {
  local display=:$1 name=$2 size=$3 profile=$4 resource=$5 skin=${6:-scry} typed=${7:-}
  local dir=$tmp/$name xvfb sim term window
  mkdir -p "$dir/home"
  "$tmp/fleetlab" -profile "$profile" -dir "$dir" >"$dir/sim.log" 2>&1 & sim=$!
  Xvfb "$display" -screen 0 3200x2000x24 -dpi 192 >/dev/null 2>&1 & xvfb=$!
  # shellcheck disable=SC2064 # expand now: these are locals
  trap "kill $sim $xvfb 2>/dev/null || true" EXIT
  sleep 3

  local config kubeconfig fleet
  config=$(echo "$dir"/sim-*/scry)
  kubeconfig=$(dirname "$config")/kubeconfig
  fleet=$(sed -n 's/.*--fleet \([^ ]*\).*/\1/p' "$dir/sim.log" | head -1)
  mkdir -p "$config/skins" && cp skins/*.yaml "$config/skins/"

  # +pc keeps bold black text black, as most terminals do.
  DISPLAY=$display LC_ALL=C.UTF-8 COLORTERM=truecolor HOME=$dir/home SCRY_SKIN=$skin \
    SCRY_CONFIG_DIR=$config SCRY_LOGS_DIR=$dir xterm -u8 +pc -tn xterm-256color \
    -fa 'JetBrains Mono' -fs 11 -bg '#141414' -fg '#e6e6e6' -b 16 -bw 0 +sb -geometry "$size+0+0" \
    -e execs/scry --ephemeral --splashless --kubeconfig "$kubeconfig" --fleet "$fleet" -A -c "$resource" & term=$!
  # shellcheck disable=SC2064
  trap "kill $term $sim $xvfb 2>/dev/null || true" EXIT
  sleep 10
  export DISPLAY=$display
  window=$(xdotool search --class xterm | tail -n1)
  xdotool windowfocus "$window"
  if [ -n "$typed" ]; then
    xdotool type --delay 60 "$typed"
    xdotool key Return
    sleep 12 # until the status message has gone
  fi
  import -window "$window" "site/src/assets/$name.png"
}

(shoot 91 fleet 124x23 shop deployments) & a=$!
(shoot 92 fleet-phone 56x23 shop deployments) & b=$!
(shoot 93 drift 124x23 shop deployments scry :drift) & c=$!
(shoot 94 gpus 150x28 gpu gpu) & d=$!
(shoot 95 skin-nord 124x23 shop deployments nord) & e=$!
for pid in $a $b $c $d $e; do wait "$pid"; done
