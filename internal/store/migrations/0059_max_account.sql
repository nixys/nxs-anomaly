CREATE UNIQUE INDEX nxs_max_account ON nxs_anomaly_users ((data->>'max_id'))
WHERE COALESCE(data->>'max_id','')<>'';
