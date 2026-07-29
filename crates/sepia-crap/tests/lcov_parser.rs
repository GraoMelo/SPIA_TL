use sepia_crap::lcov::{parse_str, FileCoverage};

#[test]
fn parses_minimal_lcov() {
    let text = "\
SF:src/lib.rs
DA:1,1
DA:2,5
DA:3,0
end_of_record
";
    let cov = parse_str(text).unwrap();
    let k = cov.files.keys().next().unwrap().clone();
    let f: &FileCoverage = cov.files.get(&k).unwrap();
    assert_eq!(f.total_lines, 3);
    assert_eq!(f.executed_lines, vec![1, 2]);
}

#[test]
fn range_coverage_basic() {
    let text = "\
SF:src/lib.rs
DA:1,1
DA:2,0
DA:3,1
DA:4,0
DA:5,1
end_of_record
";
    let cov = parse_str(text).unwrap();
    let k = cov.files.keys().next().unwrap().clone();
    let f: &FileCoverage = cov.files.get(&k).unwrap();
    assert!((f.range_coverage(1, 3) - (2.0 / 3.0 * 100.0)).abs() < 1e-9);
    assert!((f.range_coverage(2, 5) - (2.0 / 4.0 * 100.0)).abs() < 1e-9);
    assert_eq!(f.range_coverage(10, 11), 0.0);
}

#[test]
fn relaxed_lookup_matches_suffix() {
    let text = "\
SF:/work/sepia-rs/crates/sepia-fsutil/src/lib.rs
DA:10,1
DA:11,1
end_of_record
";
    let cov = parse_str(text).unwrap();
    let found = cov
        .lookup_relaxed("crates/sepia-fsutil/src/lib.rs")
        .expect("must find");
    assert_eq!(found.total_lines, 2);
}
