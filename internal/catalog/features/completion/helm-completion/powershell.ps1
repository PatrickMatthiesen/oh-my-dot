if (Get-Command helm -ErrorAction SilentlyContinue) {
    $omdHook = helm completion powershell | Out-String
    if ($LASTEXITCODE -eq 0 -and $omdHook) {
        Invoke-Expression $omdHook
    }
    Remove-Variable omdHook
}
