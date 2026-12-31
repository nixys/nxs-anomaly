// Zabbix 6.0 / 7.0 webhook media script. Use separate problem and recovery subjects.
var p = JSON.parse(value), req = new HttpRequest(), tags = {};
if (!/^[01]$/.test(p.state) || !/^[1-9][0-9]*$/.test(p.event)) {
    throw 'Invalid trigger event';
}
if (p.tags) {
    JSON.parse(p.tags).forEach(function (item) { tags[item.tag] = String(item.value); });
}
req.addHeader('Content-Type: application/json');
req.post(p.endpoint, JSON.stringify({
    event_id: p.event, value: p.state, name: p.name, severity: p.severity,
    host: p.host, tags: tags
}));
if (req.getStatus() !== 202) {
    throw 'Anomaly ingestion failed, HTTP ' + req.getStatus();
}
return 'OK';
