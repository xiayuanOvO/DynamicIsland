function Get-DeviceProperty($properties, [string]$key) {
    if ($properties -is [System.Collections.IDictionary]) {
        return ,$properties[$key]
    }
    # Windows PowerShell can project WinRT properties as key-value pairs.
    foreach ($property in $properties) {
        if ($property.Key -eq $key) { return ,$property.Value }
    }
}
