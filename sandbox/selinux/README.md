# SELinux Hardening for Dot Cloud Sandboxes

This directory contains the SELinux Type Enforcement (`dot_sandbox.te`) and File Context (`dot_sandbox.fc`) policy modules confining the three processes inside every CubeSandbox KVM/PagetableVM microVM:

| Domain | UID | Purpose | Allowed Write Scope |
| :--- | :---: | :--- | :--- |
| `dot_sandboxd_t` | `999` (`sandboxd`) | Go Guest Agent (`:49990`) managing PTY shells & files | `/workspace`, `/tmp/dot-sandboxd` |
| `dot_workspace_t` | `1000` (`workspace`) | Unprivileged AI user shell & Python/Node/Git runtime | `/workspace`, `/tmp` only (no root, no sudo, no `/etc` or TUN access) |
| `dot_tun_t` | `998` (`dottun`) | Guest Xray TUN forwarder to host Xray blacklist proxy | `tun0` char device only |

## Compiling & Installing Inside a SELinux-Enabled Guest Kernel (e.g. OpenCloudOS / RHEL / Debian SELinux)

```bash
# 1. Compile policy package (.pp)
make -f /usr/share/selinux/devel/Makefile dot_sandbox.pp

# 2. Load compiled module into kernel policy store
semodule -i dot_sandbox.pp

# 3. Label sandbox port 49990 for dot_sandboxd_t
semanage port -a -t dot_sandboxd_port_t -p tcp 49990 || \
semanage port -m -t dot_sandboxd_port_t -p tcp 49990

# 4. Restore file labels across the rootfs before snapshotting CubeSandbox template
restorecon -RFv /usr/local/bin/dot-sandboxd /usr/local/bin/xray /etc/dot-sandbox /workspace
```

Verify enforcement inside the booted microVM:
```bash
getenforce                  # Expect: Enforcing
ps -eZ | grep dot_sandboxd  # Expect: system_u:system_r:dot_sandboxd_t:s0
```
