if (Get-Command pnpm -ErrorAction SilentlyContinue) {
    $omdHook = pnpm completion pwsh | Out-String
    if ($LASTEXITCODE -eq 0 -and $omdHook) {
        Invoke-Expression $omdHook
    }
    Remove-Variable omdHook
}
