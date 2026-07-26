#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

use encoding_rs::{Encoding, UTF_8, UTF_16BE, UTF_16LE};
use std::borrow::Cow;

#[derive(Debug, thiserror::Error)]
pub enum EncodeError {
    #[error("detection failed: {0}")]
    Detection(String),
}

pub struct Detected {
    pub encoding: &'static Encoding,
    pub cleaned: Vec<u8>,
}

pub fn decode(bytes: &[u8]) -> Detected {
    let encoding = detect(bytes);
    let cleaned = encoding.decode(bytes).0.as_bytes().to_vec();
    Detected { encoding, cleaned }
}

pub fn decode_to_string(bytes: &[u8]) -> Result<Cow<'_, str>, EncodeError> {
    let Detected {
        encoding: _,
        cleaned,
    } = decode(bytes);
    String::from_utf8(cleaned)
        .map(Cow::Owned)
        .map_err(|e| EncodeError::Detection(e.to_string()))
}

fn detect(bytes: &[u8]) -> &'static Encoding {
    if bytes.len() < 2 {
        return UTF_8;
    }
    if let Some((enc, _)) = Encoding::for_bom(bytes) {
        return enc;
    }
    if likely_utf16(bytes) {
        return if likely_utf16be(bytes) {
            UTF_16BE
        } else {
            UTF_16LE
        };
    }
    if is_utf8(bytes) {
        return UTF_8;
    }
    UTF_8
}

fn is_utf8(bytes: &[u8]) -> bool {
    let (res, _, _) = UTF_8
        .new_decoder_without_bom_handling()
        .decode_to_utf8_without_replacement(bytes, &mut Vec::new(), true);
    matches!(res, encoding_rs::DecoderResult::InputEmpty)
}

fn likely_utf16(bytes: &[u8]) -> bool {
    if bytes.len() < 4 {
        return false;
    }
    let mut odds = 0u32;
    let mut evens = 0u32;
    for (i, &b) in bytes.iter().enumerate().take(64) {
        if b == 0 {
            if i % 2 == 0 {
                evens += 1;
            } else {
                odds += 1;
            }
        }
    }
    let total = (bytes.len().min(64) / 2) as u32;
    odds >= total / 2 || evens >= total / 2
}

fn likely_utf16be(bytes: &[u8]) -> bool {
    let mut odds = 0u32;
    let mut evens = 0u32;
    for (i, &b) in bytes.iter().enumerate().take(64) {
        if b == 0 {
            if i % 2 == 0 {
                evens += 1;
            } else {
                odds += 1;
            }
        }
    }
    odds < evens
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn detect_utf8() {
        assert_eq!(detect(b"hello world"), UTF_8);
    }

    #[test]
    fn detect_utf8_bom() {
        let with_bom = b"\xEF\xBB\xBFhello";
        assert_eq!(detect(with_bom), UTF_8);
    }

    #[test]
    fn decode_to_string_roundtrip() {
        let result = decode_to_string(b"test data").expect("decode");
        assert_eq!(result, "test data");
    }

    #[test]
    fn decode_utf16le_with_bom() {
        let mut utf16_bytes = vec![0xFF, 0xFE];
        for b in "hello".encode_utf16() {
            utf16_bytes.extend_from_slice(&b.to_le_bytes());
        }
        let result = decode_to_string(&utf16_bytes).expect("decode utf16le with bom");
        assert_eq!(result, "hello");
    }

    #[test]
    fn detect_utf16le_without_bom() {
        let mut utf16_bytes = Vec::new();
        for b in "hello world".encode_utf16() {
            utf16_bytes.extend_from_slice(&b.to_le_bytes());
        }
        let enc = detect(&utf16_bytes);
        assert_eq!(enc, UTF_16LE);
    }
}
