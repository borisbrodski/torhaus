// torhaus-recovery — hand a human the recovery key for their Matrix account.
//
// Element will not let anyone into an encrypted account until the session is
// verified, and verification needs either another verified device or a
// recovery key. An installation that never created one leaves its human
// locked out of their own rooms after the first new login — which is exactly
// what happened on torhaus-t1, so this is the piece that was missing.
//
// It does one of two things:
//
//	--show     create secret storage and a backup for an account that has
//	           neither, and print the recovery key. Nothing existing is lost.
//	--reset    the account already has a cross-signing identity whose private
//	           keys live only on some other device: throw that identity away,
//	           make a new one, and print the recovery key for it.
//
// --reset is destructive in one specific way, and the tool says so before it
// does anything: the old key backup is deleted, so messages encrypted before
// the reset can only be read on the devices that still hold their keys.
use matrix_sdk::{
    encryption::{recovery::RecoveryState, CrossSigningResetAuthType},
    ruma::api::client::uiaa,
    Client,
};
use std::{error::Error, process::exit};

type R<T> = Result<T, Box<dyn Error>>;

fn arg(args: &[String], name: &str) -> Option<String> {
    args.iter().position(|a| a == name).and_then(|i| args.get(i + 1)).cloned()
}

#[tokio::main]
async fn main() {
    if let Err(e) = run().await {
        eprintln!("torhaus-recovery: {e}");
        exit(1);
    }
}

async fn run() -> R<()> {
    let args: Vec<String> = std::env::args().collect();
    let home = arg(&args, "-homeserver");
    let user = arg(&args, "-user");
    let pass = arg(&args, "-password");
    let store = arg(&args, "-store").unwrap_or_else(|| "/tmp/torhaus-recovery-store".into());
    let reset = args.iter().any(|a| a == "--reset");
    let (home, user, pass) = match (home, user, pass) {
        (Some(h), Some(u), Some(p)) => (h, u, p),
        _ => {
            eprintln!(
                "usage: torhaus-recovery -homeserver URL -user LOCALPART -password PW [--reset] [-store DIR]\n\
                 \n\
                 without --reset it refuses to touch an account that already has an identity,\n\
                 because resetting one throws away the old key backup."
            );
            exit(2);
        }
    };

    let client = Client::builder()
        .homeserver_url(&home)
        .sqlite_store(&store, None)
        .build()
        .await?;
    client
        .matrix_auth()
        .login_username(&user, &pass)
        .initial_device_display_name("torhaus recovery setup")
        .await?;
    let user_id = client.user_id().ok_or("logged in without a user id")?.to_owned();
    println!("logged in as {user_id} on device {}", client.device_id().ok_or("no device")?);

    // One sync, so the client knows what this account already has.
    client.sync_once(Default::default()).await?;
    let recovery = client.encryption().recovery();
    println!("recovery state before: {:?}", recovery.state());

    let identity = client.encryption().get_user_identity(&user_id).await?;
    let has_identity = identity.is_some();
    println!("cross-signing identity on the server: {}", if has_identity { "yes" } else { "no" });

    if has_identity && !reset {
        return Err("this account already has a cross-signing identity. Its private keys are \
                    on another device, not here, so a recovery key can only be made by \
                    replacing the identity: pass --reset if that is what you want."
            .into());
    }

    if reset && has_identity {
        println!("resetting the identity (the old key backup goes with it)…");
        if let Some(handle) = recovery.reset_identity().await? {
            match handle.auth_type() {
                CrossSigningResetAuthType::Uiaa(uiaa) => {
                    let mut pw = uiaa::Password::new(
                        uiaa::UserIdentifier::from(user_id.clone()),
                        pass.clone(),
                    );
                    pw.session = uiaa.session.clone();
                    handle.reset(Some(uiaa::AuthData::Password(pw))).await?;
                }
                CrossSigningResetAuthType::OAuth(o) => {
                    return Err(format!(
                        "this homeserver wants the reset approved in a browser first: {}",
                        o.approval_url
                    )
                    .into());
                }
            }
        }
        println!("identity reset");
    }

    client.encryption().bootstrap_cross_signing_if_needed(None).await?;
    let key = recovery.enable().wait_for_backups_to_upload().await?;
    client.sync_once(Default::default()).await?;

    println!("recovery state after:  {:?}", recovery.state());
    if recovery.state() != RecoveryState::Enabled {
        eprintln!("warning: the server does not report recovery as enabled yet");
    }
    println!();
    println!("recovery key (write it down, it is shown once):");
    println!();
    println!("    {key}");
    println!();
    println!("In Element: \"Use recovery key\" on the verification screen.");

    // The device this tool used has done its job; it is not left behind.
    client.matrix_auth().logout().await?;
    let _ = std::fs::remove_dir_all(&store);
    Ok(())
}
