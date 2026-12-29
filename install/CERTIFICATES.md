# Client certificates

Every Torhaus installation has **its own certificate authority**, and every
HTTPS client has to present a certificate issued by it. Passwords still exist
where a protocol insists on them, but they are no longer enough to reach a
listener.

Why: a password travels. It can be read over a shoulder, copied out of a
password manager, phished, or reused somewhere worse. A client certificate
cannot be used without the key file that goes with it, every certificate has a
name we chose, and a single one can be taken away without touching the others.

## The commands

```sh
torhaus ca init                       # once, at install time
torhaus ca server matrix "localhost,spark.example" "127.0.0.1,192.168.1.10"
torhaus ca client boris-laptop        # one per device
torhaus ca list
torhaus ca revoke boris-laptop
```

Everything lands in `~/.local/share/torhaus/ca`:

```
ca.crt            the CA certificate — hand this to every device
ca.key            0600, never leaves this directory, never sent anywhere
serial            the next serial number
revoked           one serial per line; the listeners read it on every handshake
servers/<name>/   cert.pem, key.pem
clients/<name>/   cert.pem, key.pem, <name>.p12, p12-password.txt, serial
```

The CA is a P-256 key, valid ten years, `CA:TRUE, pathlen:0` — it can sign leaf
certificates and nothing else. Leaves are valid 825 days, with `serverAuth` or
`clientAuth` and nothing more.

## The CA that phones and browsers trust

Devices trust a second CA, which signs only the certificate of the front door:
`~/.local/share/torhaus-ca/ca.crt`. Import that one, once.

- It lies outside `~/.local/share/torhaus`, so wiping an installation leaves it
  and the next one uses it again.
- `torhaus ca device --from DIR` takes over the one of another installation, so
  several can share it. It opens nothing inside: the inner services accept only
  certificates of the installation's own CA.
- It carries name constraints: private addresses and names of a home network.
  Even with its key, nobody can pass for a site on the internet.

## Enforcing them

A listener is given the server certificate, the CA and the revocation list:

```sh
torhaus-demo proxy -dir ~/torhaus-demo \
  -human-tls 0.0.0.0:18448 \
  -tls-cert ~/.local/share/torhaus/ca/servers/matrix/cert.pem \
  -tls-key  ~/.local/share/torhaus/ca/servers/matrix/key.pem \
  -tls-ca   ~/.local/share/torhaus/ca/ca.crt \
  -tls-revoked ~/.local/share/torhaus/ca/revoked
```

With `-tls-ca` set, the listener answers `RequireAndVerifyClientCert`: a client
without a certificate from this CA never gets a connection. Each accepted
handshake is logged with the certificate's name and serial, so the audit log
says *which* device did something, not just that someone did.

**Revocation is a file of serial numbers, read on every handshake.** No CRL
distribution point, no OCSP responder — nothing that can be unreachable at the
wrong moment. `torhaus ca revoke` appends a serial and the next handshake with
that certificate fails. Nothing is restarted.

Verified by hand against the live Matrix listener:

| | result |
|---|---|
| no client certificate | `tlsv13 alert certificate required`, no connection |
| certificate from this CA | `200` |
| after `ca revoke` | `alert bad certificate`, immediately, no restart |
| another, untouched certificate | still `200` |

## The outside: the door speaks HTTPS and asks for nothing

The rule above is for the **inside**. Outside callers are people with phones
and browsers, and a phone has no key store we can fill. They therefore reach
the installation through `torhaus-edge`, which holds a client certificate on
their behalf (`CN=edge-from-outside`) and presents it to the internal listener.

The door can listen both ways, and over neither does it ask the caller for a
certificate. An installation built by `torhaus matrix install` gives it the TLS
listener only: a password or an access token has no business crossing a network
in the clear, and the plaintext one existed to move clients over.

```sh
torhaus ca server edge-outside "spark.fritz.box,localhost" "192.168.1.10,127.0.0.1"

torhaus-edge \
  -listen-tls 0.0.0.0:18443 \
  -tls-cert ~/.local/share/torhaus/ca/servers/edge-outside/cert.pem \
  -tls-key  ~/.local/share/torhaus/ca/servers/edge-outside/key.pem \
  -ca          ~/.local/share/torhaus/ca/ca.crt \
  -client-cert ~/.local/share/torhaus/ca/clients/edge-from-outside/cert.pem \
  -client-key  ~/.local/share/torhaus/ca/clients/edge-from-outside/key.pem \
  -route /_matrix=https://127.0.0.1:18448 \
  -route /.well-known/matrix=https://127.0.0.1:18448 \
  -route /admin=https://127.0.0.1:18444
```

Both routed services listen on loopback only and demand a certificate, so the
door is not a shortcut past them: it is the one caller that has one.

`-listen-tls`, `-tls-cert` and `-tls-key` belong together; the door refuses to
start with some of them. Either listener may be left out, so an installation
that wants HTTPS only drops `-listen`.

**HTTPS here is about the wire, not about identity.** It keeps a password, an
access token and a room's traffic off the local network. It says nothing about
who the caller is — which is why the door still tells the inside exactly one
thing about them (`X-Torhaus-Origin: outside`) and strips everything else they
claim. Treating a TLS connection as an identity would be the mistake this whole
arrangement exists to avoid.

The server certificate comes from the installation's own CA, so a device has to
trust `ca.crt` once — **one file to trust, no key to import, nothing secret on
the device.** A certificate from a public CA would work just as well here and
needs a real hostname; that is a later decision, not a design change.

| | result |
|---|---|
| HTTPS, no client certificate | `200` — this is the point |
| the door's certificate against our CA | verifies, `CN=edge-outside` |
| does the handshake ask for a client certificate | no |
| HTTPS, `ca.crt` not trusted | no connection — the caller's problem, not an open door |
| a path with no route, either scheme | `404` |
| what the inside is told | `outside`, and the door's name; nothing the caller claimed |

## Putting one on a device

1. Copy `ca.crt` to the device and trust it.
2. Copy `clients/<name>/<name>.p12` and import it; the password is in
   `p12-password.txt` next to it.
3. Point the client at the HTTPS address.

## Known limits

- **Not every client can present one**, and that is no longer a hole: the door
  answers it. Phones and browsers come in through the door over HTTPS with no
  certificate of their own, and the inside is reached only with one. The
  plaintext listener that used to sit next to it is gone from installed
  systems; `-listen` remains in the binary for moving a client over.
- **A certificate separates machines, not processes of one user.** Anything
  running as the installation's user can read the client certificates in
  `clients/`, so inside an installation the certificate is not what keeps the
  agent side away from the human side — see [MATRIX.md](MATRIX.md).
- Certificates expire. There is no renewal machinery yet; `ca client` reissues.
- The revocation list is per installation, which is the right scope: the CA is
  per installation too.
