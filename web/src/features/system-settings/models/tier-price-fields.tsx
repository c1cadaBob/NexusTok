/*
Copyright (C) 2023-2026 c1cadaBob

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@c1cadabob.dev
*/
import { ChevronDown } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import type { PricingCurrency } from '@/features/model-pricing/currency'
import { PricingAmountInput } from '@/features/model-pricing/pricing-amount-input'
import { BILLING_EXTRA_VARS } from '@/features/pricing/lib/billing-expr'
import type { VisualPrice } from '@/features/pricing/lib/billing-expression/visual'
import {
  CACHE_PRICING_MODES,
  getCachePricingMode,
  getCachePriceLabels,
  type CachePricingMode,
} from '@/features/pricing/lib/cache-pricing'
import { cn } from '@/lib/utils'

const PRICE_VARS = BILLING_EXTRA_VARS.map((variable) => ({
  ...variable,
  key: variable.key as VisualPrice['variable'],
}))
const CACHE_PRICE_VARS = PRICE_VARS.filter(
  (variable) => variable.group === 'cache'
)
const MEDIA_PRICE_VARS = PRICE_VARS.filter(
  (variable) => variable.group === 'media'
)
type PriceFieldProps = {
  currency: PricingCurrency
  label: string
  hint?: string
  value: number | string
  onChange: (next: string) => void
  included?: boolean
  onInclude?: (included: boolean) => void
  invalid?: boolean
}

function PriceField({
  label,
  hint,
  value,
  onChange,
  currency,
  included,
  onInclude,
  invalid,
}: PriceFieldProps) {
  const id = useId()
  const { t } = useTranslation()
  return (
    <div className='w-48 max-w-full space-y-0.5'>
      <div className='flex items-center gap-1'>
        {onInclude && (
          <Checkbox
            aria-label={t('Include {{price}}', { price: label })}
            checked={included}
            onCheckedChange={(checked) => onInclude(checked === true)}
          />
        )}
        <Label htmlFor={id} className='text-muted-foreground text-xs'>
          {label}
        </Label>
      </div>
      <PricingAmountInput
        id={id}
        currency={currency}
        aria-label={label}
        value={value}
        onChange={onChange}
        disabled={included === false}
        aria-invalid={invalid || undefined}
        className='h-8 w-full'
      />
      {hint && <p className='text-muted-foreground text-xs'>{hint}</p>}
    </div>
  )
}

type TierPriceFieldsProps = {
  billingUnit?: 'token' | 'request'
  fixedPrice?: string
  onBillingUnitChange?: (unit: 'token' | 'request') => void
  onFixedPriceChange?: (value: string) => void
  currency: PricingCurrency
  prices: Partial<Record<VisualPrice['variable'], number | string>>
  onChange: (variable: VisualPrice['variable'], value: string) => void
  onInclude?: (variable: VisualPrice['variable'], included: boolean) => void
  modelName?: string
  onRemoveCachePrices: (variables: VisualPrice['variable'][]) => void
  invalidVariables?: string[]
}
export function TierPriceFields(props: TierPriceFieldsProps) {
  const { t } = useTranslation()
  // 文档表单中显式零价也参与计费。旧表单用零表示不单独计价。
  const configured = CACHE_PRICE_VARS.filter((v) =>
    props.onInclude
      ? props.prices[v.key] !== undefined
      : Number(props.prices[v.key] ?? 0) !== 0
  )
  const inferred = getCachePricingMode(
    configured.map((v) => v.key),
    props.modelName
  )
  const [selection, setSelection] = useState<CachePricingMode | null>(null)
  const [pending, setPending] = useState<CachePricingMode | null>(null)
  const cacheMode =
    selection &&
    configured.every((v) =>
      CACHE_PRICING_MODES[selection].variables.includes(v.key)
    )
      ? selection
      : inferred
  const removedPrices = pending
    ? configured.filter(
        (v) => !CACHE_PRICING_MODES[pending].variables.includes(v.key)
      )
    : []
  const hasMediaPricing = MEDIA_PRICE_VARS.some((variable) =>
    props.onInclude
      ? props.prices[variable.key] !== undefined
      : Number(props.prices[variable.key] ?? 0) > 0
  )
  const [mediaOpen, setMediaOpen] = useState(hasMediaPricing)
  useEffect(() => {
    if (hasMediaPricing) setMediaOpen(true)
  }, [hasMediaPricing])
  const renderPriceVariable = (
    variable: Pick<(typeof PRICE_VARS)[number], 'key' | 'label'>
  ) => (
    <PriceField
      key={variable.key}
      currency={props.currency}
      label={t(getCachePriceLabels(variable, cacheMode).label)}
      value={props.prices[variable.key] ?? 0}
      onChange={(value) => props.onChange(variable.key, value)}
      included={
        props.onInclude ? props.prices[variable.key] !== undefined : undefined
      }
      onInclude={
        props.onInclude
          ? (included) => props.onInclude?.(variable.key, included)
          : undefined
      }
      invalid={props.invalidVariables?.includes(variable.key)}
    />
  )
  const billingControl = props.onBillingUnitChange && (
    <Select
      items={[
        { value: 'token', label: t('Per token') },
        { value: 'request', label: t('Per-call') },
      ]}
      value={props.billingUnit ?? 'token'}
      onValueChange={(value) => {
        if (value === 'token' || value === 'request') {
          props.onBillingUnitChange?.(value)
        }
      }}
    >
      <SelectTrigger
        aria-label={t('Tier billing mode')}
        size='sm'
        className='w-full sm:w-48'
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent alignItemWithTrigger={false}>
        <SelectGroup>
          <SelectItem value='token'>{t('Per token')}</SelectItem>
          <SelectItem value='request'>{t('Per-call')}</SelectItem>
        </SelectGroup>
      </SelectContent>
    </Select>
  )
  if (props.billingUnit === 'request') {
    return (
      <>
        {billingControl}
        <PriceField
          currency={props.currency}
          label={t('Price per request')}
          value={props.fixedPrice ?? ''}
          onChange={(value) => props.onFixedPriceChange?.(value)}
          hint={`${props.currency.symbol}/${t('request')}`}
          invalid={props.invalidVariables?.includes('fixed')}
        />
      </>
    )
  }
  return (
    <>
      {billingControl}
      <div className='space-y-2'>
        <div className='flex items-center justify-between gap-3'>
          <Label className='text-sm font-semibold'>{t('Token prices')}</Label>
          <span className='bg-muted text-muted-foreground rounded-md px-2 py-1 text-xs'>
            {props.currency.symbol}/{t('1M token')}
          </span>
        </div>

        <div className='space-y-3'>
          <div className='flex flex-wrap gap-x-4 gap-y-2'>
            {renderPriceVariable({ key: 'p', label: 'Input price' })}
            {renderPriceVariable({ key: 'c', label: 'Output price' })}
          </div>

          <div className='space-y-2'>
            <Label className='text-xs'>{t('Cache billing method')}</Label>
            <ToggleGroup
              aria-label={t('Cache billing method')}
              value={[cacheMode]}
              spacing={2}
              variant='outline'
              className='grid w-full grid-cols-1 sm:grid-cols-3'
              onValueChange={(values) => {
                const mode = values[0] as CachePricingMode | undefined
                if (!mode || mode === cacheMode) return
                if (
                  configured.some(
                    (v) => !CACHE_PRICING_MODES[mode].variables.includes(v.key)
                  )
                ) {
                  setPending(mode)
                } else setSelection(mode)
              }}
            >
              {Object.entries(CACHE_PRICING_MODES).map(([mode, option]) => (
                <ToggleGroupItem
                  key={mode}
                  value={mode}
                  aria-label={t(option.label)}
                  className='aria-pressed:border-primary aria-pressed:bg-accent h-auto min-h-14 min-w-0 flex-col items-start gap-1 px-3 py-2 text-left whitespace-normal'
                >
                  <span className='text-xs font-medium'>{t(option.label)}</span>
                  <span className='text-muted-foreground text-xs font-normal'>
                    {option.hints.map((hint) => t(hint)).join(' / ')}
                  </span>
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
            <div className='flex flex-wrap items-end gap-x-4 gap-y-2'>
              {CACHE_PRICE_VARS.filter((v) =>
                CACHE_PRICING_MODES[cacheMode].variables.includes(v.key)
              ).map(renderPriceVariable)}
            </div>
            <ConfirmDialog
              open={pending !== null}
              onOpenChange={(open) => {
                if (!open) setPending(null)
              }}
              title={t('Switch cache billing method?')}
              desc={t(
                'Switching to {{method}} will remove {{prices}} from this tier.',
                {
                  method: pending ? t(CACHE_PRICING_MODES[pending].label) : '',
                  prices: removedPrices
                    .map((v) => t(getCachePriceLabels(v, cacheMode).label))
                    .join(', '),
                }
              )}
              confirmText={t('Switch method')}
              handleConfirm={() => {
                if (!pending) return
                setSelection(pending)
                setPending(null)
                props.onRemoveCachePrices(removedPrices.map((v) => v.key))
              }}
            />
          </div>
        </div>
      </div>

      {/* Media prices */}
      <div className='space-y-1.5'>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='h-7 px-2 text-xs'
          onClick={() => setMediaOpen((prev) => !prev)}
        >
          <ChevronDown
            className={cn(
              'mr-1 h-3 w-3 transition-transform',
              mediaOpen && 'rotate-180'
            )}
          />
          {t('Media pricing')}
        </Button>
        {mediaOpen && (
          <div className='flex flex-wrap gap-x-4 gap-y-2'>
            {MEDIA_PRICE_VARS.map(renderPriceVariable)}
          </div>
        )}
      </div>
    </>
  )
}
