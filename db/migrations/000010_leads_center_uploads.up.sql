ALTER TABLE meta_lead_submissions
 DROP CONSTRAINT meta_lead_submissions_check,
 ADD CONSTRAINT meta_lead_submissions_check CHECK (
  source_status <> 'paid_form' OR contact_format = 'upload_v1'
  OR (form_id IS NOT NULL AND form_id <> '' AND ad_id IS NOT NULL AND ad_id <> '')
 );
