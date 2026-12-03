-- Format conversion, stage 2: naming templates per library. See docs/conversion.md.
--
-- libraries.naming_template (0001) is the template for books that belong to a series, this column the one
-- for books without a series. NULL in either means "standard": the layout Tsundoku has always used.
-- Templates are stored in canonical form (English tokens), e.g. '{author}/{series}/{number:00} - {title}'.
ALTER TABLE libraries ADD COLUMN naming_template_noseries TEXT;
