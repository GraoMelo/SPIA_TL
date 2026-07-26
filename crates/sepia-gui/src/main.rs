#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

slint::slint! {
    import { Button, LineEdit, VerticalBox, HorizontalBox, ListView, ScrollView } from "std-widgets.slint";

    export component SepiaWindow inherits Window {
        in-out property <string> status: "Ready";
        in-out property <string> bundle-path: "";
        in-out property <string> workspace-path: "";
        in-out property <string> sha256-input: "";
        in-out property <string> search-query: "";
        in-out property <[string]> event-text: [];
        in-out property <int> current-tab: 0;

        callback run-analyze(string, string, string);
        callback open-workspace(string);
        callback search-events(string, string);
        callback set-tab(int);

        VerticalBox {
            Text { text: "Sépia DFIR"; font-size: 20px; font-weight: 700; }
            HorizontalBox {
                Button { text: "Analyze"; clicked => { set-tab(0); } }
                Button { text: "Browse"; clicked => { set-tab(1); } }
                Button { text: "Search"; clicked => { set-tab(2); } }
            }
            if (current-tab == 0) : VerticalBox {
                Text { text: "Bundle path (.tar.zst)"; }
                LineEdit { text <=> bundle-path; }
                Text { text: "Workspace directory"; }
                LineEdit { text <=> workspace-path; }
                Text { text: "Expected SHA-256 (optional)"; }
                LineEdit { text <=> sha256-input; }
                Button { text: "Run Analyze"; clicked => { run-analyze(bundle-path, workspace-path, sha256-input); } }
                Text { text <=> status; }
            }
            if (current-tab == 1) : VerticalBox {
                Text { text: "Workspace path"; }
                HorizontalBox {
                    LineEdit { text <=> workspace-path; }
                    Button { text: "Open"; clicked => { open-workspace(workspace-path); } }
                }
                ScrollView { ListView {
                    for t in event-text : Text { text: t; }
                }}
            }
            if (current-tab == 2) : VerticalBox {
                HorizontalBox {
                    LineEdit { text <=> workspace-path; }
                    LineEdit { text <=> search-query; }
                    Button { text: "Search"; clicked => { search-events(workspace-path, search-query); } }
                }
                ScrollView { ListView {
                    for t in event-text : Text { text: t; }
                }}
            }
        }
    }
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let _ = tracing_subscriber::fmt()
        .with_env_filter("sepia=info")
        .try_init();

    let ui = SepiaWindow::new()?;
    let weak = ui.as_weak();

    ui.on_set_tab({
        let weak = weak.clone();
        move |tab| {
            weak.unwrap().set_current_tab(tab);
        }
    });

    ui.on_run_analyze({
        let weak = weak.clone();
        move |bundle, workspace, sha256| {
            let w_for_thread = weak.clone();
            weak.unwrap().set_status("Running analyze...".into());
            let bundle = bundle.to_string();
            let workspace = workspace.to_string();
            let sha256 = if sha256.is_empty() {
                None
            } else {
                Some(sha256.to_string())
            };
            std::thread::spawn(move || {
                let w = w_for_thread.clone();
                let rt = tokio::runtime::Runtime::new().expect("tokio rt");
                let result = rt.block_on(sepia_app::analyze(sepia_app::AnalyzeRequest {
                    bundle: bundle.into(),
                    workspace: workspace.into(),
                    expected_sha256: sha256,
                }));
                let (msg, items_vec) = match result {
                    Ok(r) => {
                        let mut events = Vec::new();
                        let parent = r
                            .events_path
                            .parent()
                            .map(|p| p.to_path_buf())
                            .unwrap_or_default();
                        let _ = gui::read_events_in(&parent, &mut events);
                        let items: Vec<slint::SharedString> = events
                            .iter()
                            .map(|e| {
                                slint::SharedString::from(format!(
                                    "#{} {} | {}",
                                    trunc(&e.event_id, 12),
                                    e.event_type,
                                    trunc(&e.description, 80)
                                ))
                            })
                            .collect();
                        (format!("Complete. {} events", events.len()), items)
                    }
                    Err(e) => (format!("Error: {e}"), vec![]),
                };
                let _ = slint::invoke_from_event_loop(move || {
                    let ui = w.unwrap();
                    ui.set_event_text(std::rc::Rc::new(slint::VecModel::from(items_vec)).into());
                    ui.set_status(msg.into());
                });
            });
        }
    });

    ui.on_open_workspace({
        let weak = weak.clone();
        move |path| {
            let wp = path.to_string();
            let w = weak.clone();
            std::thread::spawn(move || {
                let events = match gui::read_events(std::path::Path::new(&wp)) {
                    Ok(e) => e,
                    Err(err) => {
                        let w2 = w.clone();
                        let _ = slint::invoke_from_event_loop(move || {
                            w2.unwrap().set_status(format!("Error: {err}").into());
                        });
                        return;
                    }
                };
                let items: Vec<slint::SharedString> = events
                    .iter()
                    .map(|e| {
                        slint::SharedString::from(format!(
                            "#{} {} | {}",
                            trunc(&e.event_id, 12),
                            e.event_type,
                            trunc(&e.description, 80)
                        ))
                    })
                    .collect();
                let c = events.len();
                let w2 = w.clone();
                let _ = slint::invoke_from_event_loop(move || {
                    let u = w2.unwrap();
                    u.set_event_text(std::rc::Rc::new(slint::VecModel::from(items)).into());
                    u.set_status(format!("{c} events loaded").into());
                });
            });
        }
    });

    ui.on_search_events({
        let weak = weak.clone();
        move |workspace, query| {
            let wp = workspace.to_string();
            let q = query.to_string();
            let w = weak.clone();
            std::thread::spawn(move || {
                let events = match gui::read_events(std::path::Path::new(&wp)) {
                    Ok(e) => e,
                    Err(err) => {
                        let w2 = w.clone();
                        let _ = slint::invoke_from_event_loop(move || {
                            w2.unwrap().set_status(format!("Error: {err}").into());
                        });
                        return;
                    }
                };
                let results = sepia_search::query(&events, &q, 0, 100);
                let items: Vec<slint::SharedString> = results
                    .iter()
                    .map(|e| {
                        slint::SharedString::from(format!(
                            "#{} {} | {} | user:{}",
                            trunc(&e.event_id, 12),
                            e.event_type,
                            trunc(&e.description, 60),
                            e.user.as_deref().unwrap_or("-")
                        ))
                    })
                    .collect();
                let c = results.len();
                let w2 = w.clone();
                let _ = slint::invoke_from_event_loop(move || {
                    let u = w2.unwrap();
                    u.set_event_text(std::rc::Rc::new(slint::VecModel::from(items)).into());
                    u.set_status(format!("Found {c} results").into());
                });
            });
        }
    });

    ui.run()?;
    Ok(())
}

fn trunc(s: &str, n: usize) -> String {
    if s.len() <= n {
        s.to_string()
    } else {
        format!("{}...", &s[..n])
    }
}

mod gui {
    use sepia_domain::EventRecord;
    use std::path::Path;

    pub fn read_events(workspace: &Path) -> Result<Vec<EventRecord>, String> {
        let mut events = Vec::new();
        read_events_in(&workspace.join("hosts"), &mut events)?;
        sepia_timeline::sort(&mut events);
        Ok(events)
    }

    pub fn read_events_in(dir: &Path, events: &mut Vec<EventRecord>) -> Result<(), String> {
        let entries = match std::fs::read_dir(dir) {
            Ok(e) => e,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok(()),
            Err(e) => return Err(e.to_string()),
        };
        for entry in entries {
            let path = entry.map_err(|e| e.to_string())?.path();
            if path.is_dir() {
                read_events_in(&path, events)?;
                continue;
            }
            if path.extension().is_none_or(|ext| ext != "jsonl")
                || !path
                    .file_name()
                    .is_some_and(|n| n.to_string_lossy().starts_with("events-"))
            {
                continue;
            }
            let text = std::fs::read_to_string(path).map_err(|e| e.to_string())?;
            for line in text.lines().filter(|l| !l.trim().is_empty()) {
                events.push(serde_json::from_str(line).map_err(|e| e.to_string())?);
            }
        }
        Ok(())
    }
}
