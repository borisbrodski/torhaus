# The root part, in full

Torhaus is installed and run by an ordinary user. Exactly **three commands**
need root, they are typed by a human, and they are listed here in full. No
script in this repository runs them, and nothing in Torhaus calls `sudo`.

`./install/torhaus root-steps [USER]` prints the same list filled in for a
given user and marks what is already done on that machine.

---

## Why there is a root part at all

A microVM is started by opening `/dev/kvm`. That device is `root:kvm 0660`, so
the only question root has to answer is *which user may ask the kernel for a
VM*. That is one group membership. The other two commands are the user itself
and `loginctl enable-linger`, so its services survive a logout.

Everything else — Firecracker, the jailer binary, the guest kernel, the agent
image, the VMs and their state — lives under that user's home and needs no
privileges at all.

---

## 1. The user that owns the installation

```sh
sudo adduser --disabled-password --gecos '' torhaus-t2
```

**What it does:** creates an ordinary unprivileged user. Torhaus lives entirely
inside its home; one user per installation is how two installations stay apart
on one machine.

**Why root:** only root creates users.

**Check:** `getent passwd torhaus-t2`
**Undo:** `sudo deluser --remove-home torhaus-t2`

Skip it if the user already exists. On this machine `torhaus-t1`, `torhaus-t2`
and `torhaus-t3` were created earlier as test users.

## 2. Let its services survive a logout

```sh
sudo loginctl enable-linger torhaus-t2
```

**What it does:** allows that user's systemd services to keep running when
nobody is logged in. Without it, the gateway and the VMs stop the moment the
last session ends.

**Why root:** lingering is a system-level flag per user.

**Check:** `ls /var/lib/systemd/linger/` — the user is listed.
**Undo:** `sudo loginctl disable-linger torhaus-t2`

## 3. Let it use KVM

```sh
sudo usermod -aG kvm torhaus-t2
```

**What it does:** adds the user to the group that owns `/dev/kvm`
(`crw-rw---- root kvm`). This is what lets Firecracker start a microVM. It
grants nothing else: no filesystem access, no network capability, no way to
touch another user's VMs.

**Why root:** only root changes group membership.

**Check:** `id -nG torhaus-t2 | tr ' ' '\n' | grep -x kvm`, and as that user
`python3 -c "import os; os.close(os.open('/dev/kvm', os.O_RDWR)); print('ok')"`

**Undo:** `sudo gpasswd -d torhaus-t2 kvm`

**Takes effect at the next login of that user.** Over SSH, open a new session.

---

## What is explicitly *not* part of the root step

- **No packages are installed.** Torhaus fetches Firecracker and the guest
  kernel itself, into the user's home, pinned and hash-checked
  ([`versions.env`](versions.env)).
- **Nothing is written outside that user's home.** No `/usr/local`, no
  `/etc`, no unit files in `/etc/systemd`.
- **No sudoers rule, no setuid binary, no daemon running as root.**
- **No capabilities** are granted to any Torhaus binary.

If an administrator *prefers* a machine-wide install, Torhaus will use
`/usr/local/lib/torhaus/bin` and `/usr/local/share/torhaus/kernels` when they
exist. That is a choice, not a requirement, and nothing here creates them.

---

## Status on this machine (checked 2026-11-29)

| User | exists | lingering | in group `kvm` | `/dev/kvm` usable |
|---|---|---|---|---|
| `torhaus-t1` | yes | yes | yes | yes |
| `torhaus-t2` | yes | yes | yes | **verified** |
| `torhaus-t3` | yes | yes | yes | yes |
| `agent` | yes | yes | no | no |

So on the Spark **there is nothing left to run as root**: the test users were
set up that way already, and the whole installation proceeds under
`torhaus-t2` without privileges.

---

## The one root thing still ahead: networking

A VM with a network device needs a tap interface and firewall rules, and both
need root. That helper is **not written and not installed**. Until it is:

- VMs are started **with no network device at all**, which is the strictest
  version of the fence and needs no privileges;
- the guest's own fence self-test runs in that state and will run unchanged
  against the networked variant later.

When the helper arrives it will be documented here in the same way, command by
command, with what it does and how to undo it. Expected shape: one small
root-owned binary that creates a named network namespace with a tap device and
a default-deny ruleset, started through a single-purpose sudoers entry or a
systemd unit, never a general-purpose root shell.
