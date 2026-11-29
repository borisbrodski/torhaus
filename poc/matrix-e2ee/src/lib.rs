//! Shared pieces of the encrypted Matrix path.
//!
//! The homeserver of an installation listens on a Unix socket and nothing else,
//! which is the right shape for it: a socket has file permissions, a port does
//! not. The Matrix SDK speaks HTTP over TCP, so the two are bridged here, in
//! the process that needs it, on a loopback port that belongs to that process.

use std::error::Error;
use tokio::{
    io::{AsyncReadExt, AsyncWriteExt},
    net::{TcpListener, UnixStream},
};

pub type R<T> = Result<T, Box<dyn Error + Send + Sync>>;

// ---- the homeserver listens on a Unix socket, reqwest speaks TCP ---------------
//
// A tiny forwarder bridges the two and adds X-Forwarded-For, which Synapse needs
// when it has no TCP listener at all (its login fails without it). The port is on
// the loopback interface only; localhost is not a security boundary, so the test
// installation accepts that and the real one will use a socket-aware client.

pub fn find(hay: &[u8], needle: &[u8]) -> Option<usize> {
    hay.windows(needle.len()).position(|w| w == needle)
}

pub async fn start_forwarder(unix_path: String) -> R<u16> {
    let listener = TcpListener::bind("127.0.0.1:0").await?;
    let port = listener.local_addr()?.port();
    tokio::spawn(async move {
        loop {
            let (mut tcp, _) = match listener.accept().await {
                Ok(v) => v,
                Err(_) => continue,
            };
            let path = unix_path.clone();
            tokio::spawn(async move {
                let mut buf: Vec<u8> = Vec::with_capacity(8192);
                let mut tmp = [0u8; 8192];
                let head_end = loop {
                    match tcp.read(&mut tmp).await {
                        Ok(0) => return,
                        Ok(n) => buf.extend_from_slice(&tmp[..n]),
                        Err(_) => return,
                    }
                    if let Some(i) = find(&buf, b"\r\n\r\n") {
                        break i + 4;
                    }
                    if buf.len() > 1 << 20 {
                        return;
                    }
                };
                let head = String::from_utf8_lossy(&buf[..head_end]).to_string();
                let mut out = String::with_capacity(head.len() + 64);
                for (i, line) in head.split("\r\n").enumerate() {
                    if line.is_empty() {
                        continue;
                    }
                    let low = line.to_ascii_lowercase();
                    if i > 0 && (low.starts_with("connection:") || low.starts_with("x-forwarded-for:")) {
                        continue;
                    }
                    out.push_str(line);
                    out.push_str("\r\n");
                    if i == 0 {
                        out.push_str("X-Forwarded-For: 127.0.0.1\r\n");
                        out.push_str("Connection: close\r\n");
                    }
                }
                out.push_str("\r\n");
                let mut ux = match UnixStream::connect(&path).await {
                    Ok(v) => v,
                    Err(_) => return,
                };
                if ux.write_all(out.as_bytes()).await.is_err() {
                    return;
                }
                if ux.write_all(&buf[head_end..]).await.is_err() {
                    return;
                }
                let _ = tokio::io::copy_bidirectional(&mut tcp, &mut ux).await;
            });
        }
    });
    Ok(port)
}


