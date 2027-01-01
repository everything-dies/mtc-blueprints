-- name: SumPostLikes :one
SELECT COALESCE(SUM(delta), 0)::bigint
FROM public.post_like_buckets
WHERE tenant = current_setting('app.tenant', true)
  AND post_id = @post_id::text;

-- name: SuggestTermsByPrefix :many
SELECT term, weight
FROM public.catalog_terms
WHERE tenant = current_setting('app.tenant', true)
  AND term ILIKE @prefix::text || '%'
ORDER BY weight DESC, term ASC
LIMIT @lim::int;

-- name: HoldReservation :exec
INSERT INTO public.reservations (id, listing_id, guest_id, check_in, check_out, status)
VALUES (@id, @listing_id, @guest_id, @check_in, @check_out, 'held');

-- name: ConfirmReservation :execrows
UPDATE public.reservations
SET status = 'confirmed', version = version + 1
WHERE id = @id AND version = @expected_version;

-- name: CompletePrompt :exec
INSERT INTO public.prompt_completions (id, prompt_text, model_name, response_text)
VALUES (@id, @prompt_text, @model_name, @response_text);

-- name: InitFileSync :exec
INSERT INTO public.sync_files (id, file_path, object_key, expected_sha256, status)
VALUES (@id, @file_path, @object_key, @expected_sha256, 'pending');

-- name: CommitFileSync :execrows
UPDATE public.sync_files
SET status = @status, actual_sha256 = @actual_sha256, size_bytes = @size_bytes, version = version + 1
WHERE id = @id;

-- name: IndexCatalogTerm :exec
INSERT INTO public.catalog_terms (id, term, weight)
VALUES (@id, @term, @weight)
ON CONFLICT (tenant, id) DO NOTHING;

-- name: IngestVideo :exec
INSERT INTO public.video_assets (id, title, raw_object_key, status)
VALUES (@id, @title, @raw_object_key, 'uploaded');

-- name: PublishVideoManifest :execrows
UPDATE public.video_assets
SET manifest_key = @manifest_key, renditions_json = @renditions_json, status = 'published', version = version + 1
WHERE id = @id;

-- name: GetSyncFile :one
SELECT * FROM public.sync_files WHERE id = @id;
