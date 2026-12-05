fn main() -> Result<(), Box<dyn std::error::Error>> {
    println!("cargo:rerun-if-changed=bundled/modules.rs");
    println!("cargo:rerun-if-changed=src/program_bindings.js");
    if !std::path::Path::new("bundled/modules.rs").is_file() {
        return Err(
            "Build the bundled libraries with npm ci --ignore-scripts and npm run build".into(),
        );
    }
    let protoc = protoc_bin_vendored::protoc_bin_path()?;
    // SAFETY: build scripts are single-threaded here; setting PROTOC before
    // tonic-build invokes prost-build is the documented way to select a
    // hermetic protoc binary.
    unsafe {
        std::env::set_var("PROTOC", protoc);
    }
    tonic_prost_build::configure()
        .build_server(true)
        .build_client(false)
        .compile_protos(&["../proto/jsworker.proto"], &["../proto"])?;
    Ok(())
}
