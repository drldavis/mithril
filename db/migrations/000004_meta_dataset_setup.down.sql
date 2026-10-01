UPDATE provider_connections SET meta_ad_account_id = NULL, meta_ad_account_name = NULL,
    meta_ad_account_currency = NULL, meta_ad_account_timezone = NULL
WHERE provider = 'meta' AND meta_ad_account_id IS NOT NULL AND meta_dataset_id IS NULL;

ALTER TABLE provider_connections
    DROP CONSTRAINT meta_selection_complete,
    DROP CONSTRAINT meta_selection_ids_nonempty,
    DROP CONSTRAINT meta_selection_provider,
    DROP COLUMN meta_setup_baseline_ids,
    ADD CONSTRAINT meta_selection_complete CHECK (
        num_nonnulls(meta_ad_account_id, meta_ad_account_name, meta_ad_account_currency,
            meta_ad_account_timezone, meta_dataset_id, meta_dataset_name) IN (0, 6)
    ),
    ADD CONSTRAINT meta_selection_ids_nonempty CHECK (
        length(btrim(meta_ad_account_id)) > 0 AND length(btrim(meta_dataset_id)) > 0
    ),
    ADD CONSTRAINT meta_selection_provider CHECK (provider = 'meta' OR
        num_nonnulls(meta_ad_account_id, meta_ad_account_name, meta_ad_account_currency,
            meta_ad_account_timezone, meta_dataset_id, meta_dataset_name) = 0);
