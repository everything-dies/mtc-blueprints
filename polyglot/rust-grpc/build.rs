fn main() -> Result<(), Box<dyn std::error::Error>> {
    println!("cargo:rerun-if-changed=../../service.proto");
    tonic_build::configure()
        .build_server(false)
        .compile_protos(&["../../service.proto"], &["../.."])?;
    Ok(())
}
