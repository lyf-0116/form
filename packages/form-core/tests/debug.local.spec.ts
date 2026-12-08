import { expect, it } from 'vitest'
import { FieldApi, FormApi } from '../src/index'

it('debug nested move', () => {
  const form = new FormApi({
    defaultValues: {
      teams: [{ members: ['a', 'b', 'c'] }],
    },
  })
  form.mount()
  new FieldApi({ form, name: 'teams' }).mount()
  new FieldApi({ form, name: 'teams[0].members' }).mount()
  const member0 = new FieldApi({ form, name: 'teams[0].members[0]' })
  member0.mount()
  const member1 = new FieldApi({ form, name: 'teams[0].members[1]' })
  member1.mount()
  const member2 = new FieldApi({ form, name: 'teams[0].members[2]' })
  member2.mount()

  member0.handleBlur()
  member1.handleBlur()
  form.moveFieldValues('teams[0].members', 0, 2)
  const afterForward = form.baseStore.get().fieldMetaBase
  // eslint-disable-next-line no-console
  console.log(
    'forward',
    [0, 1, 2].map(
      (i) => afterForward[`teams[0].members[${i}]` as never]?.isBlurred,
    ),
    member0.state.meta.isBlurred,
    member1.state.meta.isBlurred,
    member2.state.meta.isBlurred,
  )
  form.moveFieldValues('teams[0].members', 2, 0)
  const afterBackward = form.baseStore.get().fieldMetaBase
  // eslint-disable-next-line no-console
  console.log(
    'backward',
    [0, 1, 2].map(
      (i) => afterBackward[`teams[0].members[${i}]` as never]?.isBlurred,
    ),
    member0.state.meta.isBlurred,
    member1.state.meta.isBlurred,
    member2.state.meta.isBlurred,
  )
  expect(member1.state.meta.isBlurred).toBe(true)
})
