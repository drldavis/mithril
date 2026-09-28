-- Old selections may reference Kevin's existing datasets. They must not be reused.
UPDATE provider_connections SET meta_ad_account_id = NULL, meta_ad_account_name = NULL,
    meta_ad_account_currency = NULL, meta_ad_account_timezone = NULL,
    meta_dataset_id = NULL, meta_dataset_name = NULL
WHERE provider = 'meta' AND meta_dataset_id IS NOT NULL;

ALTER TABLE provider_connections
    ADD COLUMN meta_setup_baseline_ids text[],
    DROP CONSTRAINT meta_selection_complete,
    DROP CONSTRAINT meta_selection_ids_nonempty,
    DROP CONSTRAINT meta_selection_provider,
    ADD CONSTRAINT meta_selection_complete CHECK (
        num_nonnulls(meta_ad_account_id, meta_ad_account_name, meta_ad_account_currency,
            meta_ad_account_timezone) IN (0, 4)
        AND num_nonnulls(meta_dataset_id, meta_dataset_name) IN (0, 2)
        AND (meta_dataset_id IS NULL OR meta_ad_account_id IS NOT NULL)
        AND (meta_setup_baseline_ids IS NULL OR meta_ad_account_id IS NOT NULL)
    ),
    ADD CONSTRAINT meta_selection_ids_nonempty CHECK (
        (meta_ad_account_id IS NULL OR length(btrim(meta_ad_account_id)) > 0)
        AND (meta_dataset_id IS NULL OR length(btrim(meta_dataset_id)) > 0)
    ),
    ADD CONSTRAINT meta_selection_provider CHECK (provider = 'meta' OR
        num_nonnulls(meta_ad_account_id, meta_ad_account_name, meta_ad_account_currency,
            meta_ad_account_timezone, meta_dataset_id, meta_dataset_name, meta_setup_baseline_ids) = 0);
