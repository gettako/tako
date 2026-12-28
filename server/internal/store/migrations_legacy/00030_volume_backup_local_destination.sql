-- +goose Up
-- An empty destination used to mean the default bucket while the console called it local storage. It
-- now means local storage, so plans that were uploading keep the bucket they uploaded to.
UPDATE service_volume_backup_configs
SET destination_bucket_id = COALESCE((
    SELECT json_extract(b.value, '$.id')
    FROM cluster_settings s, json_each(CASE WHEN json_valid(s.value) AND json_type(s.value) = 'array' THEN s.value ELSE '[]' END) b
    WHERE s.key = 's3_buckets' AND b.type = 'object'
    ORDER BY COALESCE(json_extract(b.value, '$.isDefault'), 0) DESC, b.key
    LIMIT 1
), '')
WHERE destination_bucket_id = '';

-- +goose Down
SELECT 1;
