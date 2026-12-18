#!/usr/bin/env bash
# ==============================================================================
# Client Network Tuning Script for High-Throughput Remote Load Testing (1000+ RPS)
# ==============================================================================
set -euo pipefail

echo "================================================================="
echo "  Applying Linux Kernel Networking Optimizations for Load Client  "
echo "================================================================="

# 1. Enable TIME_WAIT socket recycling for outgoing connections
echo "[1/5] Enabling tcp_tw_reuse..."
sudo sysctl -w net.ipv4.tcp_tw_reuse=1

# 2. Expand ephemeral port range from standard 28k to 55k ports
echo "[2/5] Expanding ip_local_port_range (10240 to 65535)..."
sudo sysctl -w net.ipv4.ip_local_port_range="10240 65535"

# 3. Increase socket backlog and SYN queues to eliminate connection dropping
echo "[3/5] Increasing somaxconn & tcp_max_syn_backlog..."
sudo sysctl -w net.core.somaxconn=65535
sudo sysctl -w net.ipv4.tcp_max_syn_backlog=32768
sudo sysctl -w net.core.netdev_max_backlog=65535

# 4. Shorten FIN-WAIT timeout to free closed sockets faster
echo "[4/5] Shortening tcp_fin_timeout to 15s..."
sudo sysctl -w net.ipv4.tcp_fin_timeout=15

# 5. Expand process file descriptor limit
echo "[5/5] Expanding ulimit open file descriptors..."
ulimit -n 65535 || true

echo "================================================================="
echo "  Client Network Tuning Successfully Applied!                    "
echo "================================================================="
