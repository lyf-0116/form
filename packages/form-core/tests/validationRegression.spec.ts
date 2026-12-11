import { afterEach, expect, it, vi } from 'vitest'
import { FieldApi, FormApi } from '../src/index'
import { sleep } from './utils'

afterEach(() => {
  vi.useRealTimers()
})

it('debounces rapid async change validation by default', async () => {
  vi.useFakeTimers()
  const validate = vi.fn(async ({ value }: { value: string }) => {
    await sleep(10)
    return value === 'bad' ? 'bad value' : undefined
  })

  const form = new FormApi({ defaultValues: { name: '' } })
  form.mount()
  const field = new FieldApi({
    form,
    name: 'name',
    validators: { onChangeAsync: validate },
  })
  field.mount()

  for (let i = 0; i < 500; i++) {
    field.setValue(`v${i}`)
    await vi.advanceTimersByTimeAsync(1)
  }
  await vi.runAllTimersAsync()

  expect(validate.mock.calls.length).toBeLessThan(10)
})

it('reports every invalid field after a single submit', async () => {
  const form = new FormApi({
    defaultValues: {
      a: '',
      b: '',
      c: '',
      d: '',
      e: '',
    },
  })
  form.mount()

  const fields = Object.keys(form.state.values).map((name) => {
    const field = new FieldApi({
      form,
      name: name as keyof typeof form.state.values,
      validators: {
        onSubmit: ({ value }) => (value ? undefined : `${name} required`),
        ...(name === 'a'
          ? {
              onChange: ({ value }: { value: string }) =>
                value ? undefined : 'a required',
            }
          : {}),
      },
    })
    field.mount()
    return field
  })

  fields[0]!.setValue('')
  await form.handleSubmit()

  expect(fields.map((field) => field.state.meta.errors[0])).toEqual([
    'a required',
    'b required',
    'c required',
    'd required',
    'e required',
  ])
})

it('clears downstream values when an upstream listener resets them', async () => {
  const form = new FormApi({
    defaultValues: { country: 'CN', province: 'ZJ' },
  })
  form.mount()

  const country = new FieldApi({
    form,
    name: 'country',
    listeners: {
      onChange: () => form.setFieldValue('province', ''),
    },
  })
  const province = new FieldApi({ form, name: 'province' })
  country.mount()
  province.mount()

  country.setValue('US')

  expect(form.getFieldValue('province')).toBe('')
})

it('clears values along onChangeListenTo links', async () => {
  const form = new FormApi({
    defaultValues: { country: 'CN', province: 'ZJ', city: 'HZ' },
  })
  form.mount()

  const country = new FieldApi({ form, name: 'country' })
  const province = new FieldApi({
    form,
    name: 'province',
    validators: { onChangeListenTo: ['country'] },
  })
  const city = new FieldApi({
    form,
    name: 'city',
    validators: { onChangeListenTo: ['province'] },
  })
  country.mount()
  province.mount()
  city.mount()

  country.setValue('US')

  expect(form.getFieldValue('province')).toBe('')
  expect(form.getFieldValue('city')).toBe('')
})

it('does not apply an async result after the field value changes', async () => {
  let resolveOld!: () => void
  const old = new Promise<void>((resolve) => {
    resolveOld = resolve
  })

  const form = new FormApi({ defaultValues: { name: '' } })
  form.mount()
  const field = new FieldApi({
    form,
    name: 'name',
    validators: {
      onChangeAsyncDebounceMs: 0,
      onChangeAsync: async ({ value }) => {
        if (value === 'old') {
          await old
          return 'old is taken'
        }
        return undefined
      },
    },
  })
  field.mount()

  field.setValue('old')
  await vi.waitFor(() => expect(field.state.meta.isValidating).toBe(true))
  field.setValue('new', { dontValidate: true })
  resolveOld()
  await new Promise((resolve) => setTimeout(resolve, 0))

  expect(field.state.meta.errorMap.onChange).toBeUndefined()
})

it('keeps full-field validation under budget and state bounded', async () => {
  const count = 500
  const defaultValues: Record<string, string> = Object.fromEntries(
    Array.from({ length: count }, (_, i) => [`f${i}`, '']),
  )
  const form = new FormApi({ defaultValues })
  form.mount()

  for (let i = 0; i < count; i++) {
    const field = new FieldApi({
      form,
      name: `f${i}` as keyof typeof defaultValues,
      validators: {
        onChange: ({ value }) => (value ? undefined : `f${i} is required`),
      },
    })
    field.mount()
  }

  const before = Object.keys(form.baseStore.state.fieldMetaBase).length
  const start = performance.now()
  await form.validateAllFields('submit')
  const elapsed = performance.now() - start

  for (let i = 0; i < 1000; i++) {
    form.setFieldValue(`f${i % count}` as never, `v${i}` as never)
  }
  const startAfterInputs = performance.now()
  await form.validateAllFields('submit')
  const elapsedAfterInputs = performance.now() - startAfterInputs

  expect(elapsed).toBeLessThan(45)
  expect(elapsedAfterInputs).toBeLessThan(45)
  expect(Object.keys(form.baseStore.state.fieldMetaBase).length).toBe(before)
})
