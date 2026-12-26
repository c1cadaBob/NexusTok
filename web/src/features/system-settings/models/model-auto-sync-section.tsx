import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getSyncLocaleOptions } from '@/features/models/constants'

import {
  SettingsControlChildren,
  SettingsControlGroup,
  SettingsForm,
  SettingsSwitchField,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'
import {
  positiveIntegerSchema,
  safeNumberFieldProps,
} from '../utils/numeric-field'

const intervalError = 'Enter a whole number from 1 to 525600.'
const minutes = positiveIntegerSchema(intervalError).max(525600, intervalError)
const schema = z.object({
  metadata_enabled: z.boolean(),
  metadata_minutes: minutes,
  locale: z.enum(['zh', 'en', 'ja']),
  pricing_enabled: z.boolean(),
  pricing_minutes: minutes,
})
type SyncSettings = z.infer<typeof schema>

const defaults: SyncSettings = {
  metadata_enabled: false,
  metadata_minutes: 1440,
  locale: 'zh',
  pricing_enabled: false,
  pricing_minutes: 1440,
}

function parseSettings(raw: string): SyncSettings {
  if (!raw) return defaults
  try {
    return schema.safeParse(JSON.parse(raw)).data ?? defaults
  } catch {
    return defaults
  }
}

export function ModelAutoSyncSection(props: { value: string }) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const initial = parseSettings(props.value)
  const form = useForm<SyncSettings>({
    defaultValues: initial,
    resolver: zodResolver(schema),
  })
  useResetForm(form, initial)
  const busy = form.formState.isSubmitting || update.isPending
  const locales = getSyncLocaleOptions(t)
  const save = form.handleSubmit((values) => {
    update.mutate(
      { key: 'ModelAutoSync', value: JSON.stringify(values) },
      { onSuccess: () => form.reset(values) }
    )
  })
  const tasks = [
    {
      enabled: 'metadata_enabled',
      minutes: 'metadata_minutes',
      label: t('Automatically sync model metadata'),
      description: t(
        'Fill in missing models and update descriptions, icons, tags and vendors. Models marked Keep local are skipped. Existing endpoints, matching rules and visibility stay unchanged.'
      ),
      interval: t('Metadata sync interval (minutes)'),
    },
    {
      enabled: 'pricing_enabled',
      minutes: 'pricing_minutes',
      label: t('Automatically sync model pricing'),
      description: t(
        'Use models.dev for missing, default and previously synced prices. Skip manual overrides and models marked Keep local. Changes affect billing.'
      ),
      interval: t('Pricing sync interval (minutes)'),
    },
  ] as const
  return (
    <SettingsSection title={t('Automatic model sync')}>
      <Form {...form}>
        <SettingsForm onSubmit={save} autoComplete='off'>
          <SettingsPageFormActions
            onSave={save}
            isSaving={busy}
            isSaveDisabled={!form.formState.isDirty}
          />
          {tasks.map((task) => (
            <SettingsControlGroup key={task.enabled}>
              <FormField
                control={form.control}
                name={task.enabled}
                render={({ field }) => (
                  <SettingsSwitchField
                    controlId={field.name}
                    checked={field.value}
                    onCheckedChange={field.onChange}
                    disabled={busy}
                    label={task.label}
                    description={task.description}
                  />
                )}
              />
              <SettingsControlChildren className='grid gap-4 pb-2 sm:grid-cols-2'>
                <FormField
                  control={form.control}
                  name={task.minutes}
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{task.interval}</FormLabel>
                      <FormControl>
                        <Input
                          type='number'
                          min={1}
                          max={525600}
                          step={1}
                          disabled={busy}
                          {...safeNumberFieldProps(field)}
                        />
                      </FormControl>
                      <FormMessage role='alert' />
                    </FormItem>
                  )}
                />
                {task.enabled === 'metadata_enabled' && (
                  <FormField
                    control={form.control}
                    name='locale'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('Metadata language')}</FormLabel>
                        <Select
                          value={field.value}
                          items={locales}
                          disabled={busy}
                          onValueChange={(value) => {
                            if (value) field.onChange(value)
                          }}
                        >
                          <FormControl>
                            <SelectTrigger className='w-full'>
                              <SelectValue />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {locales.map((locale) => (
                              <SelectItem
                                key={locale.value}
                                value={locale.value}
                              >
                                {locale.label}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
              </SettingsControlChildren>
            </SettingsControlGroup>
          ))}
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
