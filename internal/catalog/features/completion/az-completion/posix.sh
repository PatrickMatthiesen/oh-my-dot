if command -v az >/dev/null 2>&1 && command -v register-python-argcomplete >/dev/null 2>&1; then
    if _omd_az_hook="$(register-python-argcomplete --shell {{ .ShellName }} az)"; then
        eval "$_omd_az_hook"
    fi
    unset _omd_az_hook
fi
