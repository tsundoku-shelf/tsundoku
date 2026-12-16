-- Write-back into EPUB/CBZ files failed for archives with directory entries ("zip: write to directory").
-- That is fixed, so the jobs that gave up with this error run again.
UPDATE metadata_jobs SET state = 'queued', attempts = 0, not_before = 0, last_error = NULL
WHERE kind = 'writeback' AND state = 'failed' AND last_error LIKE '%zip: write to directory%';
