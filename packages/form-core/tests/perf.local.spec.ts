import { it } from 'vitest'
import { FieldApi, FormApi } from '../src/index'

function bench(label: string, fn: () => void, rounds = 200) {
  for (let i = 0; i < 20; i++) fn()
  const start = performance.now()
  for (let i = 0; i < rounds; i++) fn()
  const elapsed = performance.now() - start
  // eslint-disable-next-line no-console
  console.log(`${label}: ${(elapsed / rounds).toFixed(3)}ms/op`)
}

it('flat 240 fields', () => {
  const defaultValues: Record<string, string> = {}
  for (let i = 0; i < 240; i++) defaultValues[`field${i}`] = 'initial'
  const form = new FormApi({ defaultValues })
  form.mount()
  const fields: FieldApi<any, any, any>[] = []
  for (let i = 0; i < 240; i++) {
    const field = new FieldApi({ form, name: `field${i}` } as never)
    field.mount()
    fields.push(field)
  }
  let n = 0
  bench('flat setValue', () => {
    fields[120]!.setValue(`v${n++}` as never)
  })
  bench('flat setValue no validate/listener', () => {
    fields[120]!.setValue(`v${n++}` as never, {
      dontValidate: true,
      dontRunListeners: true,
    })
  })
})

it('array 60 rows x 4 fields', () => {
  const rows = Array.from({ length: 60 }, (_, i) => ({
    a: `a${i}`,
    b: `b${i}`,
    c: `c${i}`,
    d: `d${i}`,
  }))
  const form = new FormApi({ defaultValues: { rows } })
  form.mount()
  const fields: FieldApi<any, any, any>[] = []
  for (let i = 0; i < 60; i++) {
    for (const key of ['a', 'b', 'c', 'd']) {
      const field = new FieldApi({
        form,
        name: `rows[${i}].${key}`,
      } as never)
      field.mount()
      fields.push(field)
    }
  }
  let n = 0
  bench('array setValue', () => {
    fields[120]!.setValue(`v${n++}` as never)
  })
  bench('array setValue no validate/listener', () => {
    fields[120]!.setValue(`v${n++}` as never, {
      dontValidate: true,
      dontRunListeners: true,
    })
  })
  bench('array remove middle', () => {
    form.removeFieldValue('rows', 10, { dontValidate: true })
  }, 50)
})
