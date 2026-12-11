import { defineCollection } from 'astro:content'
import { z } from 'astro/zod'
import { docsSchema, i18nSchema } from '@astrojs/starlight/schema'
import { i18nLoader } from '@astrojs/starlight/loaders'
import { tsundokuDocsLoader } from './plugins/docs-loader.mjs'

export const collections = {
  // Single source of truth: the Markdown in the repository's docs/ folder.
  docs: defineCollection({ loader: tsundokuDocsLoader(), schema: docsSchema() }),
  i18n: defineCollection({
    loader: i18nLoader(),
    schema: i18nSchema({
      extend: z.object({
        'site.theme': z.string().optional(),
        'site.themePaper': z.string().optional(),
        'site.themeInk': z.string().optional(),
        'site.sponsor': z.string().optional(),
        'site.footer.tagline': z.string().optional(),
        'site.footer.nav': z.string().optional(),
        'site.footer.guides': z.string().optional(),
        'site.footer.admin': z.string().optional(),
        'site.footer.user': z.string().optional(),
        'site.footer.reference': z.string().optional(),
        'site.footer.project': z.string().optional(),
        'site.footer.github': z.string().optional(),
        'site.footer.releases': z.string().optional(),
        'site.footer.changelog': z.string().optional(),
        'site.footer.wiki': z.string().optional(),
        'site.footer.image': z.string().optional(),
        'site.footer.community': z.string().optional(),
        'site.footer.issues': z.string().optional(),
        'site.footer.contributing': z.string().optional(),
        'site.footer.security': z.string().optional(),
        'site.footer.sponsor': z.string().optional(),
        'site.footer.license': z.string().optional(),
        'site.footer.publicDomain': z.string().optional(),
      }),
    }),
  }),
}
