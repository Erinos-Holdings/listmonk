import React, { useState } from 'react';

import { HeightOutlined, RoundedCornerOutlined } from '@mui/icons-material';

import EmailLayoutPropsSchema, {
  BACKDROP_PADDING_MAX,
  EmailLayoutProps,
  getBackdropPadding,
} from '../../../../documents/blocks/EmailLayout/EmailLayoutPropsSchema';

import BaseSidebarPanel from './helpers/BaseSidebarPanel';
import BooleanInput from './helpers/inputs/BooleanInput';
import ColorInput, { NullableColorInput } from './helpers/inputs/ColorInput';
import { NullableFontFamily } from './helpers/inputs/FontFamily';
import SliderInput from './helpers/inputs/SliderInput';

// Off: the Outlook compatibility toggle is not shown (see the panel's last field).
const SHOW_OUTLOOK_TOGGLE = false;

type EmailLayoutSidebarFieldsProps = {
  data: EmailLayoutProps;
  setData: (v: EmailLayoutProps) => void;
};
export default function EmailLayoutSidebarFields({ data, setData }: EmailLayoutSidebarFieldsProps) {
  const [, setErrors] = useState<Zod.ZodError | null>(null);

  const updateData = (d: unknown) => {
    const res = EmailLayoutPropsSchema.safeParse(d);
    if (res.success) {
      setData(res.data);
      setErrors(null);
    } else {
      setErrors(res.error);
    }
  };

  return (
    <BaseSidebarPanel title="Global">
      <ColorInput
        label="Backdrop color"
        defaultValue={data.backdropColor ?? '#F5F5F5'}
        onChange={(backdropColor) => updateData({ ...data, backdropColor })}
      />
      <SliderInput
        iconLabel={<HeightOutlined />}
        units="px"
        step={4}
        marks
        min={0}
        max={BACKDROP_PADDING_MAX}
        label="Backdrop padding (top & bottom)"
        defaultValue={getBackdropPadding(data.backdropPadding)}
        onChange={(backdropPadding) => updateData({ ...data, backdropPadding })}
      />
      <ColorInput
        label="Canvas color"
        defaultValue={data.canvasColor ?? '#FFFFFF'}
        onChange={(canvasColor) => updateData({ ...data, canvasColor })}
      />
      <NullableColorInput
        label="Canvas border color"
        defaultValue={data.borderColor ?? null}
        onChange={(borderColor) => updateData({ ...data, borderColor })}
      />
      <SliderInput
        iconLabel={<RoundedCornerOutlined />}
        units="px"
        step={4}
        marks
        min={0}
        max={48}
        label="Canvas border radius"
        defaultValue={data.borderRadius ?? 0}
        onChange={(borderRadius) => updateData({ ...data, borderRadius })}
      />
      <NullableFontFamily
        label="Font family"
        defaultValue={data.fontFamily ?? 'MODERN_SANS'}
        onChange={(fontFamily) => updateData({ ...data, fontFamily })}
      />
      <ColorInput
        label="Text color"
        defaultValue={data.textColor ?? '#262626'}
        onChange={(textColor) => updateData({ ...data, textColor })}
      />
      <NullableColorInput
        label="Link color"
        defaultValue={data.linkColor ?? null}
        onChange={(linkColor) => updateData({ ...data, linkColor })}
      />
      {/* The "Outlook compatibility" toggle is hidden (the user 2026-12-09): new and converted
          documents are always ON (empty-email-message.ts, the converter), and every live visual
          campaign was ON. Kept in source, not removed: the render catalog's axis table names it
          (integrations lib/campaign-review/catalog.ts, class "fixed"), and the stored `outlook`
          field and postProcess's gate are unchanged. */}
      {SHOW_OUTLOOK_TOGGLE && (
        <BooleanInput
          label="Outlook compatibility"
          defaultValue={data.outlook ?? false}
          onChange={(outlook) => updateData({ ...data, outlook })}
        />
      )}
    </BaseSidebarPanel>
  );
}
