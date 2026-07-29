mod common;

use common::{scan_paths, write_fixture};
use sepia_crap::cc::scan_dir;
use tempfile::tempdir;

#[test]
fn simple_fn_has_cc_one() {
    let dir = tempdir().unwrap();
    let p = write_fixture(
        dir.path(),
        "crates/demo/src/lib.rs",
        "pub fn trivial() -> u32 { 42 }\n",
    );
    let entries = scan_paths(vec![p]);
    assert_eq!(entries.len(), 1);
    assert_eq!(entries[0].cc, 1);
    assert_eq!(entries[0].function, "fn trivial");
}

#[test]
fn counts_if_for_match_and_try() {
    let dir = tempdir().unwrap();
    let body = r#"
        pub fn complex(v: u32, items: &[u32]) -> Option<u32> {
            if v == 0 { return None; }
            for it in items {
                if *it > v && *it < 100 {
                    return Some(*it);
                }
            }
            match v {
                1 => Some(1),
                2 => Some(2),
                _ => None,
            }
        }

        pub fn try_chain() -> Result<u32, ()> {
            let _x = foo()?;
            let _y = bar()?;
            Ok(0)
        }
    "#;
    let p = write_fixture(dir.path(), "crates/demo/src/lib.rs", body);
    let entries = scan_paths(vec![p]);
    let complex = entries
        .iter()
        .find(|e| e.function.contains("complex"))
        .unwrap();
    // Decisions: 2 ifs + 1 && + 1 for + 2 extra match arms = 6 (+1 baseline) = 7
    assert_eq!(complex.cc, 7);

    let try_chain = entries
        .iter()
        .find(|e| e.function.contains("try_chain"))
        .unwrap();
    // 2 `?` + 1 baseline = 3
    assert_eq!(try_chain.cc, 3);
}

#[test]
fn counts_closures_and_loops() {
    let dir = tempdir().unwrap();
    let body = r#"
        pub fn loops(cond: bool) {
            while cond {
                if cond { break; }
            }
            loop {
                if cond { break; }
            }
            let _c = |x: u32, y: u32| -> u32 {
                if x > y { x } else { y }
            };
        }
    "#;
    let p = write_fixture(dir.path(), "crates/demo/src/lib.rs", body);
    let entries = scan_paths(vec![p]);
    let fn0 = entries
        .iter()
        .find(|e| e.function.contains("fn loops"))
        .unwrap();
    // while + if + loop + if (in loop body) + closure(if) = 5 + baseline = 6
    assert!(fn0.cc >= 6, "expected >=6 got {}", fn0.cc);
}

#[test]
fn impl_methods_are_recorded() {
    let dir = tempdir().unwrap();
    let body = r#"
        pub struct S(u32);
        impl S {
            pub fn new() -> Self { S(0) }
            pub fn maybe(&self) -> bool { if self.0 > 0 { true } else { false } }
        }
    "#;
    let p = write_fixture(dir.path(), "crates/demo/src/lib.rs", body);
    let entries = scan_paths(vec![p]);
    assert!(entries.iter().any(|e| e.function.contains("new")));
    let maybe = entries
        .iter()
        .find(|e| e.function.contains("maybe"))
        .unwrap();
    // 1 if + baseline = 2 (McCabe counts a single decision for if/else)
    assert_eq!(maybe.cc, 2);
}

#[test]
fn trait_default_body_is_counted() {
    let dir = tempdir().unwrap();
    let body = r#"
        pub trait T {
            fn x(&self) -> u32 {
                if true { 1 } else { 2 }
            }
        }
    "#;
    let p = write_fixture(dir.path(), "crates/demo/src/lib.rs", body);
    let entries = scan_paths(vec![p]);
    let t = entries
        .iter()
        .find(|e| e.function.contains("fn x"))
        .unwrap();
    assert_eq!(t.cc, 2);
}

#[test]
fn scan_dir_finds_crate_name_from_path() {
    let dir = tempdir().unwrap();
    let body = "pub fn x() {}\n";
    write_fixture(dir.path(), "crates/sepia-demo/src/lib.rs", body);
    let scan = scan_dir(dir.path()).unwrap();
    let x = scan
        .entries
        .iter()
        .find(|e| e.function.contains("fn x"))
        .unwrap();
    assert_eq!(x.crate_name, "sepia-demo");
}

#[test]
fn target_directory_is_ignored() {
    let dir = tempdir().unwrap();
    let ok = write_fixture(
        dir.path(),
        "crates/sepia-demo/src/lib.rs",
        "pub fn x() {}\n",
    );
    let ignored = write_fixture(
        dir.path(),
        "target/debug/build/x/out/lib.rs",
        "pub fn should_ignore() { if true {} else {} }\n",
    );
    let scan = scan_dir(dir.path()).unwrap();
    let ok_str = ok.to_string_lossy().replace('\\', "/");
    let ignored_str = ignored.to_string_lossy().replace('\\', "/");
    let names: Vec<_> = scan
        .entries
        .iter()
        .map(|e| e.file.replace('\\', "/"))
        .collect();
    assert!(
        names.iter().any(|f| f == &ok_str),
        "expected {:?} in {:?}",
        ok_str,
        names
    );
    assert!(!names.iter().any(|f| f == &ignored_str));
}
