#!/usr/bin/env bash
set -euo pipefail
dir=deployments/k8s/overlays/local/scripts
case "$1" in
  namespace) step=0001_create_namespace ;;
  sealed-secrets) step=0002_install_sealed_secrets ;;
  secrets) step=0003_apply_sealed_secrets ;;
  inotify) step=0004_setup_inotify ;;
  postgres|restore) step=0005_setup_postgres ;;
  valkey) step=0006_setup_valkey ;;
  unleash) step=0007_setup_unleash ;;
  ministack) step=0008_setup_ministack ;;
  aws-services) step=0009_setup_aws_services ;;
  databases) step=0010_setup_databases ;;
  lambdas) step=0012_setup_lambdas ;;
  lgtm) step=0013_setup_lgtm ;;
  seed|api-keys) step=0014_seed_sql ;;
  *) echo "Unknown addon: $1" >&2; exit 2 ;;
esac
exec bash "$dir/$step.sh" "$1"
