#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Deterministic event ordering and sorted-stream merge.

use sepia_domain::EventRecord;

pub fn compare(left: &EventRecord, right: &EventRecord) -> std::cmp::Ordering {
    match (&left.timestamp_utc, &right.timestamp_utc) {
        (Some(a), Some(b)) if a != b => a.cmp(b),
        (Some(_), None) => std::cmp::Ordering::Less,
        (None, Some(_)) => std::cmp::Ordering::Greater,
        _ => {
            let left_key = (
                &left.timestamp_original,
                &left.host_id,
                &left.raw_reference.artifact_id,
                &left.event_type,
                &left.event_id,
                left.raw_reference.offset,
                left.raw_reference.line,
            );
            let right_key = (
                &right.timestamp_original,
                &right.host_id,
                &right.raw_reference.artifact_id,
                &right.event_type,
                &right.event_id,
                right.raw_reference.offset,
                right.raw_reference.line,
            );
            left_key.cmp(&right_key)
        }
    }
}

pub fn sort(events: &mut [EventRecord]) {
    events.sort_by(compare);
}

pub fn merge(mut streams: Vec<Vec<EventRecord>>) -> Vec<EventRecord> {
    for stream in &mut streams {
        sort(stream);
    }
    let mut positions = vec![0_usize; streams.len()];
    let mut output = Vec::new();
    loop {
        let next = streams
            .iter()
            .enumerate()
            .filter_map(|(index, stream)| stream.get(positions[index]).map(|event| (index, event)))
            .min_by(|(_, left), (_, right)| compare(left, right));
        let Some((index, event)) = next else {
            break;
        };
        output.push(event.clone());
        positions[index] += 1;
    }
    output
}
