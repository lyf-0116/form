import type {
  FormApi,
  FormAsyncValidateOrFn,
  FormValidateOrFn,
} from './FormApi'
import type { DeepKeys } from './util-types'
import type { AnyFieldLikeMeta, AnyFieldLikeMetaBase } from './types'

export const defaultFieldMeta: AnyFieldLikeMeta = {
  isValidating: false,
  isTouched: false,
  isBlurred: false,
  isDirty: false,
  isPristine: true,
  isValid: true,
  isDefaultValue: true,
  errors: [],
  errorMap: {},
  errorSourceMap: {},
  _arrayVersion: 0,
  _pendingValidationsCount: 0,
}

export function metaHelper<
  TFormData,
  TOnMount extends undefined | FormValidateOrFn<TFormData>,
  TOnChange extends undefined | FormValidateOrFn<TFormData>,
  TOnChangeAsync extends undefined | FormAsyncValidateOrFn<TFormData>,
  TOnBlur extends undefined | FormValidateOrFn<TFormData>,
  TOnBlurAsync extends undefined | FormAsyncValidateOrFn<TFormData>,
  TOnSubmit extends undefined | FormValidateOrFn<TFormData>,
  TOnSubmitAsync extends undefined | FormAsyncValidateOrFn<TFormData>,
  TOnDynamic extends undefined | FormValidateOrFn<TFormData>,
  TOnDynamicAsync extends undefined | FormAsyncValidateOrFn<TFormData>,
  TOnServer extends undefined | FormAsyncValidateOrFn<TFormData>,
  TSubmitMeta = never,
>(
  formApi: FormApi<
    TFormData,
    TOnMount,
    TOnChange,
    TOnChangeAsync,
    TOnBlur,
    TOnBlurAsync,
    TOnSubmit,
    TOnSubmitAsync,
    TOnDynamic,
    TOnDynamicAsync,
    TOnServer,
    TSubmitMeta
  >,
) {
  /**
   * Bump the `_arrayVersion` counter on the array field's meta. This
   * provides a cheap, structural signal that adapters can subscribe to in
   * order to trigger re-renders when the array is mutated in ways that
   * `length` alone cannot detect (e.g. swaps and moves).
   */
  function bumpArrayVersion(field: DeepKeys<TFormData>) {
    formApi.baseStore.setState((prev) => {
      const currentMeta =
        (prev.fieldMetaBase[field] as AnyFieldLikeMetaBase | undefined) ??
        defaultFieldMeta
      return {
        ...prev,
        fieldMetaBase: {
          ...prev.fieldMetaBase,
          [field]: {
            ...currentMeta,
            _arrayVersion: (currentMeta._arrayVersion || 0) + 1,
          },
        },
      }
    })
  }

  /**
   * Rewrite `fieldMetaBase` in a single store update. Array operations touch
   * every shifted row, so applying the shift through `setFieldMeta` would
   * recompute the whole form state once per field and leave subscribers
   * observing half-shifted state.
   */
  function updateArrayMeta(
    field: DeepKeys<TFormData>,
    transform: (
      index: number | undefined,
      fieldKey: string,
      meta: AnyFieldLikeMetaBase,
    ) => Array<[string, AnyFieldLikeMetaBase]>,
  ) {
    formApi.baseStore.setState((prev) => {
      const prevMeta = prev.fieldMetaBase as unknown as Record<
        string,
        AnyFieldLikeMetaBase
      >
      const nextMeta: Record<string, AnyFieldLikeMetaBase> = {}

      for (const fieldKey in prevMeta) {
        const meta = prevMeta[fieldKey]!
        const index = getOwnIndex(field, fieldKey)

        if (index === undefined) {
          nextMeta[fieldKey] = meta
          continue
        }

        for (const [nextKey, nextFieldMeta] of transform(
          index,
          fieldKey,
          meta,
        )) {
          nextMeta[nextKey] = nextFieldMeta
        }
      }

      const currentMeta =
        nextMeta[field] ?? (defaultFieldMeta as AnyFieldLikeMetaBase)
      nextMeta[field] = {
        ...currentMeta,
        _arrayVersion: (currentMeta._arrayVersion || 0) + 1,
      }

      return {
        ...prev,
        fieldMetaBase: nextMeta as never,
      }
    })
  }

  /**
   * Handle the meta shift caused from moving a field from one index to another.
   */
  function handleArrayMove(
    field: DeepKeys<TFormData>,
    fromIndex: number,
    toIndex: number,
  ) {
    updateArrayMeta(field, (index, fieldKey, meta) => {
      if (index === undefined) {
        return [[fieldKey, meta]]
      }

      let nextIndex = index
      if (fromIndex < toIndex) {
        if (index === fromIndex) {
          nextIndex = toIndex
        } else if (index > fromIndex && index <= toIndex) {
          nextIndex = index - 1
        }
      } else if (fromIndex > toIndex) {
        if (index === fromIndex) {
          nextIndex = toIndex
        } else if (index > toIndex && index <= fromIndex) {
          nextIndex = index + 1
        }
      }

      return [[setIndex(field, fieldKey, nextIndex), meta]]
    })
  }

  /**
   * Handle the meta shift from removing a field at the specified index.
   */
  function handleArrayRemove(field: DeepKeys<TFormData>, index: number) {
    updateArrayMeta(field, (currIndex, fieldKey, meta) => {
      if (currIndex === undefined) {
        return [[fieldKey, meta]]
      }
      if (currIndex === index) {
        return []
      }
      return [
        [
          currIndex > index
            ? setIndex(field, fieldKey, currIndex - 1)
            : fieldKey,
          meta,
        ],
      ]
    })
  }

  /**
   * Handle the meta shift from swapping two fields at the specified indeces.
   */
  function handleArraySwap(
    field: DeepKeys<TFormData>,
    index: number,
    secondIndex: number,
  ) {
    updateArrayMeta(field, (currIndex, fieldKey, meta) => {
      if (currIndex === undefined) {
        return [[fieldKey, meta]]
      }
      if (currIndex === index) {
        return [[setIndex(field, fieldKey, secondIndex), meta]]
      }
      if (currIndex === secondIndex) {
        return [[setIndex(field, fieldKey, index), meta]]
      }
      return [[fieldKey, meta]]
    })
  }

  /**
   * Handle the meta shift from inserting a field at the specified index.
   */
  function handleArrayInsert(field: DeepKeys<TFormData>, insertIndex: number) {
    updateArrayMeta(field, (currIndex, fieldKey, meta) => {
      if (currIndex === undefined) {
        return [[fieldKey, meta]]
      }

      const entries: Array<[string, AnyFieldLikeMetaBase]> = []
      if (currIndex === insertIndex) {
        // The previous row at this index moves down; the inserted row starts
        // with empty interaction/error state.
        entries.push([fieldKey, getEmptyFieldMeta()])
      }
      entries.push([
        currIndex >= insertIndex
          ? setIndex(field, fieldKey, currIndex + 1)
          : fieldKey,
        meta,
      ])
      return entries
    })
  }

  function getOwnIndex(
    field: DeepKeys<TFormData>,
    fieldKey: string,
  ): number | undefined {
    // Only the index belonging to `field` may move; a nested array field such
    // as `teams[0].members` carries indices of its own that must stay put.
    const prefix = `${field}[`
    const closing = fieldKey.indexOf(']', prefix.length)
    if (!fieldKey.startsWith(prefix) || closing === -1) {
      return undefined
    }

    const index = Number(fieldKey.slice(prefix.length, closing))
    return Number.isInteger(index) && index >= 0 ? index : undefined
  }

  function setIndex(
    field: DeepKeys<TFormData>,
    fieldKey: string,
    index: number,
  ): string {
    const prefix = `${field}[`
    const closing = fieldKey.indexOf(']', prefix.length)
    return `${prefix}${index}${fieldKey.slice(closing)}`
  }

  const getEmptyFieldMeta = (): AnyFieldLikeMetaBase =>
    defaultFieldMeta as AnyFieldLikeMetaBase

  return {
    bumpArrayVersion,
    handleArrayMove,
    handleArrayRemove,
    handleArraySwap,
    handleArrayInsert,
  }
}
