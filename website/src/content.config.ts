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
      }),
    }),
  }),
}
