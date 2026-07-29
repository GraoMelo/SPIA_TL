//! Cyclomatic Complexity (McCabe-style) extraction for Rust sources.
//!
//! Walks a directory of `.rs` files, parses each one with `syn`, and counts
//! decision points inside every `fn`/`async fn`/`impl`-block method and
//! named closure.  Output is a flat list of [`CcEntry`] ready for serialisation
//! and downstream CRAP calculation.
//!
//! Decision points (one each):
//! - `if` and `if let`
//! - additional arms of `match` (first arm counts as the entry branch)
//! - `for`, `while`, `loop`
//! - `?` (`ExprTry`)
//! - `&&`, `||` (`ExprBinary::Binary`)
//! - nested closures
//!
//! CC starts at 1 (per McCabe) and grows with each decision above.

use std::fs;
use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};
use syn::{visit::Visit, File, ItemFn, ImplItemFn, TraitItemFn};

use crate::{CrapError, Result};

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, Hash)]
pub struct CcEntry {
    pub crate_name: String,
    pub file: String,
    pub function: String,
    pub start_line: usize,
    pub end_line: usize,
    pub cc: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CcScan {
    pub root: String,
    pub entries: Vec<CcEntry>,
}

#[derive(Default)]
struct DecisionCounter {
    cc: u32,
}

impl<'ast> Visit<'ast> for DecisionCounter {
    fn visit_item_fn(&mut self, _: &'ast ItemFn) {}
    fn visit_impl_item_fn(&mut self, _: &'ast ImplItemFn) {}
    fn visit_trait_item_fn(&mut self, _: &'ast TraitItemFn) {}

    fn visit_expr_if(&mut self, i: &'ast syn::ExprIf) {
        self.cc += 1;
        visit_if(self, i);
    }
    fn visit_expr_if_let(&mut self, i: &'ast syn::ExprIfLet) {
        self.cc += 1;
        visit_if_let(self, i);
    }
    fn visit_expr_match(&mut self, m: &'ast syn::ExprMatch) {
        if m.arms.len() > 1 {
            self.cc += (m.arms.len() - 1) as u32;
        }
        syn::visit::visit_expr_match(self, m);
    }
    fn visit_expr_for_loop(&mut self, f: &'ast syn::ExprForLoop) {
        self.cc += 1;
        syn::visit::visit_expr_for_loop(self, f);
    }
    fn visit_expr_while(&mut self, w: &'ast syn::ExprWhile) {
        self.cc += 1;
        syn::visit::visit_expr_while(self, w);
    }
    fn visit_expr_loop(&mut self, l: &'ast syn::ExprLoop) {
        self.cc += 1;
        syn::visit::visit_expr_loop(self, l);
    }
    fn visit_expr_try(&mut self, t: &'ast syn::ExprTry) {
        self.cc += 1;
        syn::visit::visit_expr_try(self, t);
    }
    fn visit_expr_binary(&mut self, b: &'ast syn::ExprBinary) {
        if matches!(b.op, syn::BinOp::And(_) | syn::BinOp::Or(_)) {
            self.cc += 1;
        }
        syn::visit::visit_expr_binary(self, b);
    }
    fn visit_expr_closure(&mut self, c: &'ast syn::ExprClosure) {
        self.cc += 1;
        syn::visit::visit_expr_closure(self, c);
    }
}

fn visit_if<'a, V: Visit<'a>>(v: &mut V, i: &syn::ExprIf) {
    syn::visit::visit_expr_if(v, i);
}
fn visit_if_let<'a, V: Visit<'a>>(v: &mut V, i: &syn::ExprIfLet) {
    syn::visit::visit_expr_if_let(v, i);
}

struct FunctionCollector<'a> {
    crate_name: &'a str,
    file: &'a Path,
    entries: Vec<CcEntry>,
}

impl<'a> FunctionCollector<'a> {
    fn new(crate_name: &'a str, file: &'a Path) -> Self {
        Self {
            crate_name,
            file,
            entries: Vec::new(),
        }
    }

    fn record(&mut self, name: String, start: usize, end: usize, counter: DecisionCounter) {
        let cc = counter.cc.max(1);
        self.entries.push(CcEntry {
            crate_name: self.crate_name.to_string(),
            file: self.file.display().to_string(),
            function: name,
            start_line: start,
            end_line: end,
            cc,
        });
    }
}

impl<'ast> Visit<'ast> for FunctionCollector<'ast> {
    fn visit_item_fn(&mut self, i: &'ast ItemFn) {
        let name = item_fn_name(&i.sig);
        let start = i.sig.fn_token.span.start().line;
        let end = close_brace_line(&i.block);
        let mut counter = DecisionCounter::default();
        counter.visit_block(&i.block);
        self.record(name, start, end, counter);
        syn::visit::visit_item_fn(self, i);
    }
    fn visit_impl_item_fn(&mut self, i: &'ast ImplItemFn) {
        let name = item_fn_name(&i.sig);
        let start = i.sig.fn_token.span.start().line;
        let end = close_brace_line(&i.block);
        let mut counter = DecisionCounter::default();
        counter.visit_block(&i.block);
        self.record(name, start, end, counter);
        syn::visit::visit_impl_item_fn(self, i);
    }
    fn visit_trait_item_fn(&mut self, i: &'ast TraitItemFn) {
        let name = item_fn_name(&i.sig);
        let start = i.sig.fn_token.span.start().line;
        let end = match &i.default {
            Some(b) => close_brace_line(b),
            None => i.sig.fn_token.span.end().line,
        };
        let mut counter = DecisionCounter::default();
        if let Some(b) = &i.default {
            counter.visit_block(b);
        } else {
            counter.cc = counter.cc.max(1);
        }
        self.record(name, start, end, counter);
        syn::visit::visit_trait_item_fn(self, i);
    }
}

fn item_fn_name(sig: &syn::Signature) -> String {
    let mut out = String::new();
    if sig.constness.is_some() {
        out.push_str("const ");
    }
    if sig.asyncness.is_some() {
        out.push_str("async ");
    }
    if sig.unsafety.is_some() {
        out.push_str("unsafe ");
    }
    if let Some(ab) = &sig.abi {
        out.push_str("extern \"");
        out.push_str(&ab.name.as_ref().map(|l| l.value()).unwrap_or_default());
        out.push_str("\" ");
    }
    out.push_str("fn ");
    out.push_str(&sig.ident.to_string());
    out
}

fn close_brace_line(block: &syn::Block) -> usize {
    block
        .brace_token
        .span
        .close()
        .end()
        .line
}

fn crate_name_from_path(path: &Path) -> Option<String> {
    let comp = path.components().find_map(|c| match c {
        std::path::Component::Normal(s) => Some(s.to_string_lossy().to_string()),
        _ => None,
    })?;
    if comp == "crates" {
        let next = path
            .components()
            .skip_while(|c| match c {
                std::path::Component::Normal(s) => s.to_string_lossy() != "crates",
                _ => true,
            })
            .nth(2)?;
        return Some(next.to_string_lossy().to_string());
    }
    if comp == "xtask" || comp == "src" {
        return Some("xtask".to_string());
    }
    Some(comp)
}

fn is_target(path: &Path) -> bool {
    path.components().any(|c| c.as_os_str() == "target")
}

fn parse_file(crate_name: &str, path: &Path) -> Result<Vec<CcEntry>> {
    let content = fs::read_to_string(path)?;
    let ast: File = match syn::parse_file(&content) {
        Ok(f) => f,
        Err(e) => {
            return Err(CrapError::SynParse {
                path: path.display().to_string(),
                message: e.to_string(),
            });
        }
    };
    let mut visitor = FunctionCollector::new(crate_name, path);
    visitor.visit_file(&ast);
    Ok(visitor.entries)
}

pub fn scan_dir<P: AsRef<Path>>(root: P) -> Result<CcScan> {
    let root = root.as_ref();
    let files: Vec<PathBuf> = walkdir::WalkDir::new(root)
        .into_iter()
        .filter_map(Result::ok)
        .filter(|e| e.file_type().is_file())
        .map(|e| e.into_path())
        .filter(|p| p.extension().map(|x| x == "rs").unwrap_or(false))
        .filter(|p| !is_target(p))
        .collect();

    let mut entries: Vec<CcEntry> = Vec::with_capacity(files.len());
    for p in files {
        let crate_name = crate_name_from_path(&p)
            .unwrap_or_else(|| p.parent().map(|x| x.display().to_string()).unwrap_or_default());
        match parse_file(&crate_name, &p) {
            Ok(mut e) => entries.append(&mut e),
            Err(e) => eprintln!("warn: {e}"),
        }
    }

    Ok(CcScan {
        root: root.display().to_string(),
        entries,
    })
}

pub fn scan_files<P: AsRef<Path>>(files: &[P]) -> Result<CcScan> {
    let mut entries = Vec::new();
    for f in files {
        let path = f.as_ref();
        let crate_name = crate_name_from_path(path)
            .unwrap_or_else(|| path.display().to_string());
        let mut e = parse_file(&crate_name, path)?;
        entries.append(&mut e);
    }
    Ok(CcScan {
        root: String::new(),
        entries,
    })
}
