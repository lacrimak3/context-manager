fn main() {
    if let Err(error) = ctm::cli::run() {
        eprintln!("{error:#}");
        std::process::exit(2);
    }
}
