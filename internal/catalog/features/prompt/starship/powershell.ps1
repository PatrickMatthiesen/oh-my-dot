if (Get-Command starship -ErrorAction SilentlyContinue) {
    $omdHook = starship init powershell | Out-String
    if ($LASTEXITCODE -eq 0 -and $omdHook) {
        Invoke-Expression $omdHook
    }
    Remove-Variable omdHook
}
