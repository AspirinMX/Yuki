use std::cell::Cell;
use std::fs::File;
use std::io::{Read, Write};
use std::rc::Rc;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use anyhow::{Context, Result, bail};
use deno_ast::swc::ast::{ModuleDecl, ModuleItem};
use deno_ast::{MediaType, ParseParams, parse_module};
use deno_core::{
    JsRuntime, ModuleCodeString, ModuleLoadOptions, ModuleLoadReferrer, ModuleLoadResponse,
    ModuleLoader, ModuleResolveResponse, ModuleSource, ModuleSourceCode, ModuleSpecifier,
    ModuleType, OpState, ResolutionKind, op2, v8,
};
use deno_error::JsErrorBox;
use deno_resolver::npm::{ByonmInNpmPackageChecker, ByonmNpmResolver};
use deno_runtime::deno_fs::RealFs;
use deno_runtime::deno_io::{Stdio, StdioPipe};
use deno_runtime::deno_permissions::{
    Permissions, PermissionsContainer, RuntimePermissionDescriptorParser,
};
use deno_runtime::deno_web::BlobStore;
use deno_runtime::worker::{MainWorker, WorkerOptions, WorkerServiceOptions};
use serde::{Deserialize, Serialize};
use sys_traits::impls::RealSys;

use crate::program::{
    self, ChildOutput, ChildProgram, ToolBridge, op_program_tool, op_program_tool_names,
};

const PROGRAM: &str = "yuki:run_code";
const INITIALIZER: &str = "yuki:initialize";
const PACKAGE_SCHEME: &str = "yuki-package:";
const PACKAGES: &[(&str, &str)] =
    include!(concat!(env!("CARGO_MANIFEST_DIR"), "/bundled/modules.rs"));
const BUILTINS: &[&str] = &[
    "node:buffer",
    "node:crypto",
    "node:util",
    "node:url",
    "node:zlib",
];

const MAX_RESULT_BYTES: usize = 1024 * 1024;
const MAX_LOG_BYTES: usize = 64 * 1024;
const MAX_LOG_LINES: usize = 200;

fn bundled_package(name: &str) -> Option<&'static str> {
    PACKAGES
        .iter()
        .find_map(|(package, code)| (*package == name).then_some(*code))
}

fn validate_static_imports(main: &ModuleSpecifier, code: Arc<str>) -> Result<()> {
    // Deno instantiates some synthetic native modules before consulting a
    // custom loader. Check the user's static imports with Deno's parser too.
    let parsed = parse_module(ParseParams {
        specifier: main.clone(),
        text: code,
        media_type: MediaType::JavaScript,
        capture_tokens: false,
        scope_analysis: false,
        maybe_syntax: None,
    })?;
    for item in &parsed.program_ref().unwrap_module().body {
        let source = match item {
            ModuleItem::ModuleDecl(ModuleDecl::Import(import)) => Some(import.src.as_ref()),
            ModuleItem::ModuleDecl(ModuleDecl::ExportAll(export)) => Some(export.src.as_ref()),
            ModuleItem::ModuleDecl(ModuleDecl::ExportNamed(export)) => export.src.as_deref(),
            _ => None,
        };
        if let Some(source) = source {
            let name = source.value.as_str().context("Invalid module name")?;
            if !BUILTINS.contains(&name) && bundled_package(name).is_none() {
                bail!("Module {name:?} is not available in run_code");
            }
        }
    }
    Ok(())
}

#[derive(Debug, Default, Deserialize, Serialize)]
pub struct ExecOutcome {
    pub ok: bool,
    pub result_json: String,
    pub logs: Vec<String>,
    pub error: String,
    pub timed_out: bool,
    pub memory_exceeded: bool,
    pub duration_ms: u64,
}

#[derive(Default)]
struct BundledModules {
    initialized: Cell<bool>,
}

impl ModuleLoader for BundledModules {
    fn should_load_synthetic_esm(&self, name: &str) -> bool {
        // Deno can otherwise instantiate a built-in without consulting load.
        // Route excluded built-ins through the same rejecting loader as URLs.
        self.initialized.get() && !BUILTINS.contains(&name)
    }

    fn resolve(&self, name: &str, _: &str, kind: ResolutionKind) -> ModuleResolveResponse {
        let main = matches!(kind, ResolutionKind::MainModule) && name == PROGRAM;
        let initializing =
            !self.initialized.get() && (name == INITIALIZER || name.starts_with("node:"));
        let resolved = if main || initializing || BUILTINS.contains(&name) {
            name.to_owned()
        } else if bundled_package(name).is_some() {
            format!("{PACKAGE_SCHEME}{name}")
        } else {
            return Err(JsErrorBox::type_error(format!(
                "Module {name:?} is not available in run_code"
            )));
        };
        ModuleSpecifier::parse(&resolved).map_err(|err| JsErrorBox::type_error(err.to_string()))
    }

    fn load(
        &self,
        target: &ModuleSpecifier,
        _: Option<&ModuleLoadReferrer>,
        _: ModuleLoadOptions,
    ) -> ModuleLoadResponse {
        let source = target
            .as_str()
            .strip_prefix(PACKAGE_SCHEME)
            .and_then(bundled_package)
            .ok_or_else(|| {
                JsErrorBox::type_error(format!("Module {target:?} is not available in run_code"))
            });
        ModuleLoadResponse::Sync(source.map(|source| {
            ModuleSource::new(
                ModuleType::JavaScript,
                ModuleSourceCode::String(ModuleCodeString::from_static(source)),
                target,
                None,
            )
        }))
    }
}

#[derive(Default)]
struct Logs {
    lines: Vec<String>,
    bytes: usize,
}

fn truncate(value: &str, max: usize) -> &str {
    let end = value.floor_char_boundary(max.min(value.len()));
    &value[..end]
}

#[op2(fast)]
fn op_capture_log(state: &mut OpState, #[string] text: &str, is_err: bool) {
    let logs = state.borrow_mut::<Logs>();
    if logs.lines.len() >= MAX_LOG_LINES || logs.bytes >= MAX_LOG_BYTES {
        return;
    }
    let prefix = if is_err { "[error] " } else { "[log] " };
    let remaining = MAX_LOG_BYTES - logs.bytes;
    if remaining <= prefix.len() {
        return;
    }
    let text = truncate(
        text.strip_suffix('\n').unwrap_or(text),
        remaining - prefix.len(),
    );
    let line = format!("{prefix}{text}");
    logs.bytes += line.len();
    logs.lines.push(line);
}

deno_core::extension!(
    yuki_execution,
    ops = [op_program_tool, op_program_tool_names],
    esm_entry_point = "ext:yuki_execution/program_bindings.js",
    esm = [dir "src", "program_bindings.js"],
    options = { bridge: Option<ToolBridge> },
    middleware = |op| match op.name {
        "op_print" => op.with_implementation_from(&op_capture_log()),
        "op_exit" | "op_process_abort" | "op_create_worker" | "op_node_process_kill" =>
            op.disable(),
        _ => op,
    },
    state = |state, options| {
        state.put(Logs::default());
        if let Some(bridge) = options.bridge {
            state.put(bridge);
        }
    },
);

fn worker(
    main: &ModuleSpecifier,
    max_heap_bytes: usize,
    modules: Rc<BundledModules>,
    bridge: Option<ToolBridge>,
) -> Result<MainWorker> {
    let null = File::options().read(true).write(true).open("/dev/null")?;
    let stdio = Stdio {
        stdin: StdioPipe::file(null.try_clone()?),
        stdout: StdioPipe::file(null.try_clone()?),
        stderr: StdioPipe::file(null),
    };
    let permissions = PermissionsContainer::new(
        Arc::new(RuntimePermissionDescriptorParser::new(RealSys)),
        Permissions::none_without_prompt(),
    );
    let services =
        WorkerServiceOptions::<ByonmInNpmPackageChecker, ByonmNpmResolver<RealSys>, RealSys> {
            blob_store: Arc::new(BlobStore::default()),
            broadcast_channel: Default::default(),
            deno_rt_native_addon_loader: None,
            feature_checker: Arc::new(Default::default()),
            fs: Arc::new(RealFs),
            module_loader: modules,
            node_services: None,
            npm_process_state_provider: None,
            permissions,
            root_cert_store_provider: None,
            fetch_dns_resolver: Default::default(),
            shared_array_buffer_store: None,
            compiled_wasm_module_store: None,
            v8_code_cache: None,
            bundle_provider: None,
        };
    Ok(MainWorker::bootstrap_from_options(
        main,
        services,
        WorkerOptions {
            extensions: vec![yuki_execution::init(bridge)],
            create_params: Some(v8::Isolate::create_params().heap_limits(0, max_heap_bytes)),
            stdio,
            ..Default::default()
        },
    ))
}

async fn run_module(
    worker: &mut MainWorker,
    modules: &BundledModules,
    main: &ModuleSpecifier,
    code: ModuleCodeString,
    with_tools: bool,
) -> Result<String> {
    // Node's official implementations read runtime metadata while initializing.
    // Evaluate the allowed ones before removing those globals from user code.
    let initializer = BUILTINS
        .iter()
        .map(|name| format!("import {name:?};\n"))
        .collect::<String>();
    let initialize = worker
        .js_runtime
        .load_side_es_module_from_code(&ModuleSpecifier::parse(INITIALIZER)?, initializer)
        .await?;
    worker.evaluate_module(initialize).await?;
    modules.initialized.set(true);
    let runtime = &mut worker.js_runtime;
    runtime.execute_script("<run_code setup>", include_str!("restricted_globals.js"))?;
    let id = runtime.load_main_es_module_from_code(main, code).await?;
    worker.evaluate_module(id).await?;

    let runtime = &mut worker.js_runtime;
    let namespace = runtime.get_module_namespace(id)?;
    let result = {
        deno_core::scope!(scope, runtime);
        let namespace = v8::Local::new(scope, namespace);
        let default = v8::String::new(scope, "default").context("allocate export name")?;
        let value = namespace
            .get(scope, default.into())
            .context("read default export")?;
        v8::Global::new(scope, value)
    };
    let resolved = runtime.resolve(result);
    let result = runtime
        .with_event_loop_promise(resolved, Default::default())
        .await?;
    if with_tools {
        // Complete any submitted calls before returning the final response.
        runtime.run_event_loop(Default::default()).await?;
    }
    deno_core::scope!(scope, runtime);
    let result = v8::Local::new(scope, result);
    if result.is_undefined() {
        return Ok("null".to_owned());
    }
    let json =
        v8::json::stringify(scope, result).context("Default export must be JSON-serializable")?;
    if json.utf8_length(scope) > MAX_RESULT_BYTES {
        bail!("Result exceeds {MAX_RESULT_BYTES} bytes");
    }
    Ok(json.to_rust_string_lossy(scope))
}

async fn execute(
    code: String,
    max_heap_bytes: usize,
    bridge: Option<ToolBridge>,
) -> Result<ExecOutcome> {
    let main = ModuleSpecifier::parse(PROGRAM)?;
    let code: Arc<str> = code.into();
    if let Err(err) = validate_static_imports(&main, code.clone()) {
        return Ok(ExecOutcome {
            error: truncate(&err.to_string(), MAX_LOG_BYTES).to_owned(),
            ..Default::default()
        });
    }
    let modules = Rc::new(BundledModules::default());
    let with_tools = bridge.is_some();
    let mut worker = worker(&main, max_heap_bytes, modules.clone(), bridge)?;
    let limit_hit = Arc::new(AtomicBool::new(false));
    let isolate = worker.js_runtime.v8_isolate().thread_safe_handle();
    let flag = limit_hit.clone();
    worker
        .js_runtime
        .add_near_heap_limit_callback(move |limit, _| {
            flag.store(true, Ordering::Relaxed);
            isolate.terminate_execution();
            limit.saturating_add(8 * 1024 * 1024)
        });

    let result = run_module(&mut worker, &modules, &main, code.into(), with_tools).await;
    let mut storage = worker.js_runtime.op_state().borrow_mut().take::<Logs>();
    let memory_exceeded = limit_hit.load(Ordering::Relaxed);
    let (result_json, error) = match result {
        _ if memory_exceeded => (
            String::new(),
            "Execution exceeded the JS heap limit".to_owned(),
        ),
        Ok(json) => (json, String::new()),
        Err(err) => (
            String::new(),
            truncate(&err.to_string(), MAX_LOG_BYTES).to_owned(),
        ),
    };
    Ok(ExecOutcome {
        ok: error.is_empty(),
        result_json,
        logs: std::mem::take(&mut storage.lines),
        error,
        memory_exceeded,
        ..Default::default()
    })
}

pub fn run_child(heap_mb: usize, with_tools: bool) -> Result<()> {
    let mut input = std::io::stdin();
    let (code, tools) = if with_tools {
        let program: ChildProgram = program::read_blocking(&mut input)?;
        let bridge = ToolBridge::new(input, &program.tool_names)?;
        (program.code, Some(bridge))
    } else {
        let mut code = String::new();
        input.read_to_string(&mut code)?;
        (code, None)
    };
    JsRuntime::init_platform(Some(v8::new_default_platform(1, false).make_shared()));
    let runtime = tokio::runtime::Builder::new_current_thread()
        .max_blocking_threads(2)
        .enable_all()
        .build()?;
    let outcome = runtime.block_on(execute(code, heap_mb * 1024 * 1024, tools))?;
    if with_tools {
        return program::write_blocking(&ChildOutput::Finish(outcome));
    }
    let mut output = std::io::stdout().lock();
    serde_json::to_writer(&mut output, &outcome)?;
    output.flush()?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn static_imports_and_reexports_use_the_allowlist() {
        let main = ModuleSpecifier::parse(PROGRAM).unwrap();
        for code in [
            "import { createHash } from 'node:crypto';",
            "export { groupBy } from 'lodash';",
        ] {
            assert!(
                validate_static_imports(&main, code.into()).is_ok(),
                "{code}"
            );
        }
        for code in [
            "import 'node:fs';",
            "export * from 'node:fs/promises';",
            "export { default } from 'file:///dev/null';",
        ] {
            assert!(
                validate_static_imports(&main, code.into()).is_err(),
                "{code}"
            );
        }
    }
}
