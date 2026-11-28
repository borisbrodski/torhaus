# install

`torhaus` is the installer and updater, and it is meant to stay the core of the
project: everything a machine needs to run agents is set up here, in a form a
reviewer can read in one sitting.

## The split

| Part | Who runs it | What it may touch |
|---|---|---|
| `torhaus host-setup` | root, once per machine | `/usr/local/lib/torhaus`, `/usr/local/share/torhaus`, membership in the group `kvm` |
| everything else | the user that owns the installation | `~/.local/share/torhaus`, `~/.config/torhaus`, `~/.cache/torhaus` |

`torhaus host-setup --dry-run` prints the complete list of what the root part
would do, so it can be read before it is run. It installs no packages, creates
no users, starts no daemons and writes nothing outside `/usr/local`.

## Pinning

Every download is pinned with its sha256 in [`versions.env`](versions.env) and
verified on the way in. A mismatch stops the install; it is never a warning.
Nothing younger than the 14-day cooldown goes in there.

## Usage

```sh
./install/torhaus doctor                 # what is missing on this machine
sudo ./install/torhaus host-setup --user $USER
./install/torhaus install                # directories and config
./install/torhaus image build            # the agent VM image (podman → ext4)
./install/torhaus vm run --mode selftest # boot it
./install/torhaus status
./install/torhaus update                 # what is behind the pinned versions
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
