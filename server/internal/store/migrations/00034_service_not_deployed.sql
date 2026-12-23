-- +goose Up
-- A service that was created but never deployed used to read as stopped. Deployments older than the
-- retention are gone, but a live one is always kept, so nothing that ever ran is matched here.
UPDATE services SET status = 'not_deployed'
WHERE status = 'stopped' AND commit_hash = ''
  AND NOT EXISTS (SELECT 1 FROM deployments d WHERE d.service_id = services.id AND d.status != 'skipped');

-- +goose Down
UPDATE services SET status = 'stopped' WHERE status = 'not_deployed';
