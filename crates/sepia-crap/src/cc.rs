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
use syn::{File, ImplItemFn, ItemFn, TraitItemFn, visit::Visit};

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

impl DecisionCounter {
    fn new() -> Self {
        Self { cc: 1 }
    }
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

impl DecisionCounter {
    fn count_block(&mut self, block: &syn::Block) {
        for stmt in &block.stmts {
            self.count_stmt(stmt);
        }
    }

    fn count_stmt(&mut self, stmt: &syn::Stmt) {
        match stmt {
            syn::Stmt::Expr(expr, _) => self.count_expr(expr),
            syn::Stmt::Local(local) => {
                if let Some(init) = &local.init {
                    self.count_expr(&init.expr);
                }
            }
            syn::Stmt::Item(_) | syn::Stmt::Macro(_) => {}
        }
    }

    fn count_expr(&mut self, expr: &syn::Expr) {
        match expr {
            syn::Expr::If(e) => {
                self.cc += 1;
                if let Some((_, else_branch)) = &e.else_branch {
                    if let syn::Expr::If(ei) = &**else_branch {
                        self.cc += 1;
                        self.count_expr(&syn::Expr::If(ei.clone()));
                    }
                }
                self.count_expr(&e.cond);
                self.count_block(&e.then_branch);
                if let Some((_, e)) = &e.else_branch {
                    self.count_expr(e);
                }
            }
            syn::Expr::Match(e) => {
                if e.arms.len() > 1 {
                    self.cc += (e.arms.len() - 1) as u32;
                }
                self.count_expr(&e.expr);
                for arm in &e.arms {
                    if let Some((_, guard)) = &arm.guard {
                        self.count_expr(guard);
                    }
                    self.count_expr(&arm.body);
                }
            }
            syn::Expr::ForLoop(e) => {
                self.cc += 1;
                self.count_expr(&e.expr);
                self.count_block(&e.body);
            }
            syn::Expr::While(e) => {
                self.cc += 1;
                self.count_expr(&e.cond);
                self.count_block(&e.body);
            }
            syn::Expr::Loop(e) => {
                self.cc += 1;
                self.count_block(&e.body);
            }
            syn::Expr::Try(e) => {
                self.cc += 1;
                self.count_expr(&e.expr);
            }
            syn::Expr::Binary(e) => {
                if matches!(e.op, syn::BinOp::And(_) | syn::BinOp::Or(_)) {
                    self.cc += 1;
                }
                self.count_expr(&e.left);
                self.count_expr(&e.right);
            }
            syn::Expr::Closure(e) => {
                self.cc += 1;
                // Do NOT descend into closure body — those decisions belong
                // to their own (anonymous) function entry.
                let _ = e;
            }
            syn::Expr::Block(e) => self.count_block(&e.block),
            syn::Expr::Unary(e) => self.count_expr(&e.expr),
            syn::Expr::Paren(e) => self.count_expr(&e.expr),
            syn::Expr::Call(e) => {
                self.count_expr(&e.func);
                for arg in &e.args {
                    self.count_expr(arg);
                }
            }
            syn::Expr::MethodCall(e) => {
                self.count_expr(&e.receiver);
                for arg in &e.args {
                    self.count_expr(arg);
                }
            }
            syn::Expr::Tuple(e) => {
                for el in &e.elems {
                    self.count_expr(el);
                }
            }
            syn::Expr::Array(e) => {
                for el in &e.elems {
                    self.count_expr(el);
                }
            }
            syn::Expr::Assign(e) => {
                self.count_expr(&e.left);
                self.count_expr(&e.right);
            }
            syn::Expr::Field(e) => self.count_expr(&e.base),
            syn::Expr::Index(e) => {
                self.count_expr(&e.expr);
                self.count_expr(&e.index);
            }
            syn::Expr::Reference(e) => self.count_expr(&e.expr),
            syn::Expr::Return(e) => {
                if let Some(expr) = e.expr.as_deref() {
                    self.count_expr(expr);
                }
            }
            syn::Expr::Let(e) => self.count_expr(&e.expr),
            syn::Expr::Await(e) => self.count_expr(&e.base),
            syn::Expr::Async(e) => self.count_block(&e.block),
            syn::Expr::Yield(e) => {
                if let Some(expr) = e.expr.as_deref() {
                    self.count_expr(expr);
                }
            }
            syn::Expr::Break(e) => {
                if let Some(expr) = e.expr.as_deref() {
                    self.count_expr(expr);
                }
            }
            syn::Expr::Continue(_) => {}
            _ => {}
        }
    }
}

impl<'ast> Visit<'ast> for FunctionCollector<'ast> {
    fn visit_item_fn(&mut self, i: &'ast ItemFn) {
        let name = item_fn_name(&i.sig);
        let start = line_of(&i.sig.fn_token.span.start());
        let end = close_brace_line(&i.block);
        let mut counter = DecisionCounter::new();
        counter.count_block(&i.block);
        self.record(name, start, end, counter);
        syn::visit::visit_item_fn(self, i);
    }
    fn visit_impl_item_fn(&mut self, i: &'ast ImplItemFn) {
        let name = item_fn_name(&i.sig);
        let start = line_of(&i.sig.fn_token.span.start());
        let end = close_brace_line(&i.block);
        let mut counter = DecisionCounter::new();
        counter.count_block(&i.block);
        self.record(name, start, end, counter);
        syn::visit::visit_impl_item_fn(self, i);
    }
    fn visit_trait_item_fn(&mut self, i: &'ast TraitItemFn) {
        let name = item_fn_name(&i.sig);
        let start = line_of(&i.sig.fn_token.span.start());
        let end = match &i.default {
            Some(b) => close_brace_line(b),
            None => line_of(&i.sig.fn_token.span.end()),
        };
        let mut counter = DecisionCounter::new();
        if let Some(b) = &i.default {
            counter.count_block(b);
        }
        self.record(name, start, end, counter);
        syn::visit::visit_trait_item_fn(self, i);
    }
}

fn line_of(lc: &proc_macro2::LineColumn) -> usize {
    lc.line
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
    let span = block.brace_token.span.close();
    line_of(&span.end())
}

fn crate_name_from_path(path: &Path) -> Option<String> {
    let mut parts: Vec<String> = path
        .components()
        .filter_map(|c| match c {
            std::path::Component::Normal(s) => Some(s.to_string_lossy().into_owned()),
            _ => None,
        })
        .collect();
    if let Some(idx) = parts.iter().position(|p| p == "crates") {
        if let Some(name) = parts.get(idx + 1) {
            return Some(name.clone());
        }
    }
    if parts.last().map(|s| s.as_str()) == Some("xtask".into())
        || parts.iter().any(|p| p == "xtask")
    {
        return Some("xtask".to_string());
    }
    parts.pop()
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
        .filter_map(|e| e.ok())
        .filter(|e| e.file_type().is_file())
        .map(|e| e.into_path())
        .filter(|p| p.extension().map(|x| x == "rs").unwrap_or(false))
        .filter(|p| !is_target(p))
        .collect();

    let mut entries: Vec<CcEntry> = Vec::with_capacity(files.len());
    for p in files {
        let crate_name = crate_name_from_path(&p).unwrap_or_else(|| {
            p.parent()
                .map(|x| x.display().to_string())
                .unwrap_or_default()
        });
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
        let crate_name = crate_name_from_path(path).unwrap_or_else(|| path.display().to_string());
        let mut e = parse_file(&crate_name, path)?;
        entries.append(&mut e);
    }
    Ok(CcScan {
        root: String::new(),
        entries,
    })
}
