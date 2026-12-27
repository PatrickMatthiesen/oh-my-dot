if command -v pnpm >/dev/null 2>&1; then
    if _omd_pnpm_hook="$(pnpm completion {{ .ShellName }})"; then
        eval "$_omd_pnpm_hook"
    fi
    unset _omd_pnpm_hook
fi
