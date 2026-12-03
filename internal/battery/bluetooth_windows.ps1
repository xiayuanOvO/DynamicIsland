$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Runtime.WindowsRuntime

$infoType = [Windows.Devices.Enumeration.DeviceInformation, Windows.Devices.Enumeration, ContentType=WindowsRuntime]
$collectionType = [Windows.Devices.Enumeration.DeviceInformationCollection, Windows.Devices.Enumeration, ContentType=WindowsRuntime]
$asTask = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and $_.IsGenericMethodDefinition -and
    $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1'
} | Select-Object -First 1

function Wait-Result($operation, [type]$resultType, [int]$timeoutMs = -1) {
    $task = $asTask.MakeGenericMethod($resultType).Invoke($null, @($operation))
    if ($timeoutMs -ge 0 -and -not $task.Wait($timeoutMs)) {
        throw [TimeoutException]::new()
    }
    return $task.GetAwaiter().GetResult()
}

$containerProperty = 'System.Devices.ContainerId'
$categoryProperty = 'System.Devices.CategoryIds'
$batteryProperty = '{104EA319-6EE2-4701-BD47-8DDBF425BBE5} 2'
$localProperty = 'System.Devices.LocalMachine'
$connected = 'System.Devices.Connected:=System.StructuredQueryType.Boolean#True'
$containers = @{}
foreach ($container in (Wait-Result ($infoType::FindAllAsync($connected, [string[]]@($categoryProperty, $localProperty), 'DeviceContainer')) $collectionType)) {
    if (-not $container.Properties.ContainsKey($localProperty) -or -not $container.Properties[$localProperty]) {
        $containers[[guid]$container.Id] = $container
    }
}

$devices = @{}
if ($containers.Count -gt 0) {
    $present = 'System.Devices.Present:=System.StructuredQueryType.Boolean#True'
    $nodes = Wait-Result ($infoType::FindAllAsync($present, [string[]]@($containerProperty, $batteryProperty), 'Device')) $collectionType
    # Visit Bluetooth device nodes before their profile nodes so the device reading takes precedence.
    $primaryNode = '^BTH(ENUM|LE)\\DEV_'
    $nodes = $nodes | Where-Object { $_.Id -match '^BTH(ENUM|LE|LEDEVICE)\\' } |
        Sort-Object -Property @{ Expression = { $_.Id -notmatch $primaryNode } }, Id
    foreach ($node in $nodes) {
        if (-not $node.Properties.ContainsKey($containerProperty)) { continue }
        $id = [guid]$node.Properties[$containerProperty]
        $container = $containers[$id]
        if ($null -eq $container) { continue }
        if (-not $devices.ContainsKey($id)) {
            $categories = if ($container.Properties.ContainsKey($categoryProperty)) { $container.Properties[$categoryProperty] }
            $devices[$id] = @{
                ID = $id.ToString('D')
                Name = $container.Name
                Categories = [string[]]@($categories | Where-Object { $_ })
                Percent = $null
            }
        }
        $level = if ($node.Properties.ContainsKey($batteryProperty)) { $node.Properties[$batteryProperty] }
        if ($null -eq $devices[$id].Percent -and $level -is [byte] -and $level -le 100) {
            $devices[$id].Percent = [int]$level
        }
    }
}

[Console]::WriteLine((ConvertTo-Json -InputObject @($devices.Values) -Compress))
if (-not ($devices.Values | Where-Object { $null -eq $_.Percent })) { return }

$serviceType = [Windows.Devices.Bluetooth.GenericAttributeProfile.GattDeviceService, Windows.Devices.Bluetooth, ContentType=WindowsRuntime]
$characteristicsType = [Windows.Devices.Bluetooth.GenericAttributeProfile.GattCharacteristicsResult, Windows.Devices.Bluetooth, ContentType=WindowsRuntime]
$readType = [Windows.Devices.Bluetooth.GenericAttributeProfile.GattReadResult, Windows.Devices.Bluetooth, ContentType=WindowsRuntime]
$readerType = [Windows.Storage.Streams.DataReader, Windows.Storage.Streams, ContentType=WindowsRuntime]
$batteryService = [guid]'0000180f-0000-1000-8000-00805f9b34fb'
$batteryLevel = [guid]'00002a19-0000-1000-8000-00805f9b34fb'
$selector = $serviceType::GetDeviceSelectorFromUuid($batteryService)
$interfaces = Wait-Result ($infoType::FindAllAsync($selector, [string[]]@($containerProperty))) $collectionType
$byDevice = $interfaces | Where-Object { $_.Properties.ContainsKey($containerProperty) } |
    Group-Object -Property { [guid]$_.Properties[$containerProperty] }

foreach ($group in $byDevice) {
    $reading = $devices[[guid]$group.Name]
    # Multiple instances can represent separate batteries rather than the whole device.
    if ($null -eq $reading -or $null -ne $reading.Percent -or $group.Count -ne 1) { continue }
    $service = $null
    $reader = $null
    try {
        $service = Wait-Result ($serviceType::FromIdAsync($group.Group[0].Id, 'SharedReadAndWrite')) $serviceType 500
        if ($null -eq $service -or $service.Device.ConnectionStatus -ne 'Connected') { continue }
        $result = Wait-Result ($service.GetCharacteristicsForUuidAsync($batteryLevel, 'Cached')) $characteristicsType 500
        if ($result.Status -ne 'Success' -or $result.Characteristics.Count -ne 1) { continue }
        $result = Wait-Result ($result.Characteristics[0].ReadValueAsync('Uncached')) $readType 750
        if ($result.Status -ne 'Success' -or $result.Value.Length -ne 1) { continue }
        $reader = $readerType::FromBuffer($result.Value)
        $level = $reader.ReadByte()
        if ($level -le 100) {
            $reading.Percent = [int]$level
            [Console]::WriteLine((ConvertTo-Json -InputObject @($devices.Values) -Compress))
        }
    } catch {
        # A peripheral can disconnect or deny access while its other readings remain usable.
        continue
    } finally {
        if ($null -ne $reader) { $reader.Dispose() }
        if ($null -ne $service) { $service.Dispose() }
    }
}
