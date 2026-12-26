-- Company Instagram: handle without @, lowercase.
ALTER TABLE companies ADD COLUMN instagram text NOT NULL DEFAULT '';

-- Invite code for a company without a representative. The administrator sends a link with it
-- in a direct message; whoever opens it with a verified email becomes the representative at once.
-- Empty string means no code. The code is cleared once the profile has a representative.
ALTER TABLE companies ADD COLUMN invite_token text NOT NULL DEFAULT '';

-- When the administrator told a company without email about a request (manually, e.g. in a direct message).
ALTER TABLE requests ADD COLUMN relayed_at timestamptz;
CREATE INDEX requests_unrelayed ON requests (company_id) WHERE relayed_at IS NULL;
