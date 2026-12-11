#!/bin/sh
# Runs inside a Bothy Apple cluster node with a kubeadm-managed kubelet.
set -eu

case ",$(findmnt -no OPTIONS /)," in
  *,ro,*|*,emergency_ro,*) echo "The node filesystem needs repair before configuring storage." >&2; exit 1 ;;
esac

units=/etc/systemd/system
if [ -f "$units/bothy-trim.timer" ] || [ -f "$units/bothy-trim.service" ]; then
  if [ -f "$units/bothy-trim.timer" ]; then
    systemctl disable --now bothy-trim.timer
  fi
  if [ -f "$units/bothy-trim.service" ]; then
    systemctl stop bothy-trim.service
  fi
  rm -f "$units/bothy-trim.timer" "$units/bothy-trim.service"
  systemctl daemon-reload
fi

# Kubelet normally waits for pressure on the 513 GiB virtual disk. Let it
# expire unused images while it still knows which images pods are using.
config=/var/lib/kubelet/config.yaml
if grep -Eq '^imageMaximumGCAge: (0s|0h0m0s)$' "$config"; then
  sed -i 's/^imageMaximumGCAge: .*/imageMaximumGCAge: 24h/' "$config"
  systemctl restart kubelet
elif ! grep -q '^imageMaximumGCAge:' "$config"; then
  printf '\nimageMaximumGCAge: 24h\n' >> "$config"
  systemctl restart kubelet
fi
