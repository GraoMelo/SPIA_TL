#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

pub struct YaraError(pub String);

pub fn scan(_rules_path: &std::path::Path, _target: &[u8]) -> Result<Vec<YaraMatch>, YaraError> {
    Err(YaraError(
        "yara not available; requires libyara (native) + clang (bindgen)".into(),
    ))
}

#[derive(Debug, Clone, serde::Serialize, serde::Deserialize)]
pub struct YaraMatch {
    pub rule: String,
    pub namespace: String,
    pub tags: Vec<String>,
}
