if command -v bun >/dev/null 2>&1 && (( $+functions[compdef] )); then
    _omd_bun() {
        _arguments '1:command:(add build create dev help init install link outdated pm publish remove run test unlink update upgrade x)' '*:file:_files'
    }
    compdef _omd_bun bun
fi
