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

## Putting one on a device

1. Copy `ca.crt` to the device and trust it.
2. Copy `clients/<name>/<name>.p12` and import it; the password is in
   `p12-password.txt` next to it.
3. Point the client at the HTTPS address.

## Known limits

- **Not every client can present one.** Browsers and most desktop apps can;
  mobile apps often cannot, and Element on a phone is the open question for the
  Matrix path. Until that is answered, closing the plain-HTTP port would lock
  that device out, so the port is still there — enforcement on 443-style
  listeners does not help while a plaintext one is open. It is a deliberate,
  temporary hole and it is the next thing to close.
- Certificates expire. There is no renewal machinery yet; `ca client` reissues.
- The revocation list is per installation, which is the right scope: the CA is
  per installation too.
