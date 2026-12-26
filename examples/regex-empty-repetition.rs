// A short pattern that repeats nothing billions of times kept the regex crate
// busy for minutes, since only the size of the result was limited
// (CVE-2022-24713).
// whichver: package = cargo:regex
// whichver: advisory = GHSA-m5pq-gvj9-9vr8

use std::{sync::mpsc, thread, time::Duration};

fn main() {
    let (done, wait) = mpsc::channel();
    thread::spawn(move || {
        // Refusing the pattern is fine too.
        let _ = done.send(regex::Regex::new("(?:){4294967295}").is_ok());
    });
    match wait.recv_timeout(Duration::from_secs(8)) {
        Ok(_) => println!("whichver: unaffected"),
        Err(mpsc::RecvTimeoutError::Timeout) => println!("whichver: affected still compiling after 8 seconds"),
        Err(e) => panic!("{}", e),
    }
}
