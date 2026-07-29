use sepia_crap::report::{crap_score, Severity};

#[test]
fn crap_formula_full_coverage_equals_cc() {
    assert_eq!(crap_score(10, 100.0), 10.0);
    assert_eq!(crap_score(1, 100.0), 1.0);
    assert_eq!(crap_score(25, 100.0), 25.0);
}

#[test]
fn crap_formula_zero_coverage_yields_cc_squared_plus_cc() {
    // CC=10, cov=0  => 100*(1-0)^3 + 10 = 110
    assert!((crap_score(10, 0.0) - 110.0).abs() < 1e-9);
    // CC=15, cov=0  => 225+15 = 240
    assert!((crap_score(15, 0.0) - 240.0).abs() < 1e-9);
}

#[test]
fn crap_severity_thresholds() {
    assert_eq!(Severity::from_crap(0.0), Severity::Acceptable);
    assert_eq!(Severity::from_crap(29.99), Severity::Acceptable);
    assert_eq!(Severity::from_crap(30.0), Severity::Attention);
    assert_eq!(Severity::from_crap(60.0), Severity::Attention);
    assert_eq!(Severity::from_crap(60.01), Severity::Critical);
    assert_eq!(Severity::from_crap(110.0), Severity::Critical);
}

#[test]
fn crap_increases_as_coverage_drops() {
    let cc = 12_u32;
    let covered = crap_score(cc, 100.0);
    let half = crap_score(cc, 50.0);
    let none = crap_score(cc, 0.0);
    assert!(covered < half);
    assert!(half < none);
}
