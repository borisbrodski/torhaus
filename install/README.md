# install

`torhaus` is the installer and updater, and it is meant to stay the core of the
project: everything a machine needs to run agents is set up here, in a form a
reviewer can read in one sitting.

## Nothing here runs as root

A machine needs **three root commands**, typed by a human, documented one by one
in [ROOT-STEPS.md](ROOT-STEPS.md): create the user, enable lingering, add it to
the group `kvm`. `torhaus root-steps` prints them filled in for a given user and
marks what is already done. It never executes them.

Everything else — Firecracker, the guest kernel, the agent image, the VMs — is
fetched and run by the installation's own user, inside its home:

| Path | What |
|---|---|
| `~/.local/share/torhaus/bin` | firecracker, jailer |
| `~/.local/share/torhaus/kernels` | the guest kernel |
| `~/.local/share/torhaus/images` | the agent image |
| `~/.local/share/torhaus/vms` | one directory per VM |
| `~/.config/torhaus/config.env` | the installation's settings |

## Pinning

Every download is pinned with its sha256 in [`versions.env`](versions.env) and
verified on the way in. A mismatch stops the install; it is never a warning.
Nothing younger than the 14-day cooldown goes in there.

## Usage

```sh
./install/torhaus root-steps             # the three root commands, if any are missing
./install/torhaus doctor                 # what else this machine is missing
./install/torhaus install                # directories, config, firecracker, kernel
./install/torhaus image build            # the agent VM image (podman → ext4)
./install/torhaus vm run --mode selftest # boot it
./install/torhaus status
./install/torhaus update                 # refetch anything behind the pinned versions

./install/torhaus matrix install         # the human-in-the-loop channel — MATRIX.md
./install/torhaus harness install        # a harness at work behind it — HARNESS.md
./install/torhaus research install       # a second sandbox, no network yet — HARNESS.md
```

The last two build the part a human actually sees: a homeserver of this
installation's own with the hold proxy in front of it, and then a real harness
working in a room, with no network of its own and one pinned model through the
gateway. `matrix install` ends with `harness install`, so one command does both.

## Client certificates

Every installation has its own CA, and every HTTPS client has to present a
certificate from it — see [CERTIFICATES.md](CERTIFICATES.md).

```sh
torhaus ca init
torhaus ca server matrix "localhost,host.example" "127.0.0.1,10.0.0.5"
torhaus ca client boris-laptop     # writes a .p12 for the device
torhaus ca revoke boris-laptop     # takes effect at the next handshake
```

## Memory

This is written for a machine that is also serving models. Every expensive step
asks `MemAvailable` first and refuses rather than pushing the host into swap:
the image build wants ~4 GB, a VM wants its own size plus 512 MB. The VM
defaults to 2 GB and 2 vCPUs in `~/.config/torhaus/config.env`.

## The agent image

Built by podman from [`../images/agent`](../images/agent), then turned into an
ext4 image with `mke2fs -d` inside `podman unshare` — no root anywhere in that
path. It holds a Debian, a pinned Hermes from PyPI in its own venv, and one init
script. No ssh, no sudo, no credentials, no copy of the host's own Hermes setup.

### More programs in the sandbox

The agent can install nothing. What it needs beyond the image is named in
`torhaus.yaml`, as Debian packages:

```yaml
agents:
  worker:
    sandbox:
      image: developer
      debian_packages: [pgbouncer, haproxy]
```

`torhaus config apply` installs them from Debian's signed archive into an image
of this installation ([`../images/agent-packages`](../images/agent-packages)),
on top of the standard or the developer image, and restarts the sandbox. That
ends a task that is running. The agent is told in its briefing what was added
and in which version. No service is started, and the sandbox still has no
network. A name that Debian does not have stops `config apply` before anything
changes. Programs that are not in Debian cannot be added this way.
