import type { UseFormReturn } from "react-hook-form";
import type { DatasetPermission, DatasetRow } from "../datasets-api";
import { DatasetVisibility, visibilityChanges } from "../dataset-visibility";

type VisibilityFields = { permission?: string; department_ids?: string[] };
type DatasetAccess = Pick<
  DatasetRow,
  "permission" | "department_ids" | "department_names" | "operator_permission"
>;

function canShare(dataset: DatasetAccess) {
  return ((dataset.operator_permission ?? 0) & (4 | 8)) !== 0;
}

export function configurationPayload<T extends VisibilityFields>(
  values: T,
  dataset: DatasetAccess,
) {
  const { permission, department_ids, ...rest } = values;
  return canShare(dataset)
    ? { ...rest, ...visibilityChanges(dataset, permission, department_ids) }
    : rest;
}

export function ConfigurationVisibility({
  dataset,
  form,
}: {
  dataset: DatasetAccess;
  form: UseFormReturn<VisibilityFields>;
}) {
  const scope = form.watch("permission");
  const ids = form.watch("department_ids") ?? [];
  function change(value: DatasetPermission) {
    form.setValue("permission", value, { shouldDirty: true });
    if (value !== "department") form.setValue("department_ids", [], { shouldDirty: true });
    form.clearErrors("permission");
  }
  function changeDepartments(next: string[]) {
    form.setValue("department_ids", next, { shouldDirty: true });
    form.clearErrors("permission");
  }
  return (
    <div>
      <DatasetVisibility
        horizontal
        dataset={dataset}
        scope={scope}
        selected={ids}
        onChange={change}
        onDepartments={changeDepartments}
        disabled={!canShare(dataset) || form.formState.isSubmitting}
      />
      {form.formState.errors.permission && (
        <p role="alert" className="text-destructive text-xs">
          {form.formState.errors.permission.message}
        </p>
      )}
    </div>
  );
}
