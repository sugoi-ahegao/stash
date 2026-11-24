import React from "react";
import { useForkConfig } from "src/core/forkConfig";
import { GroupIDSelect } from "src/components/Groups/GroupSelect";
import { TagIDSelect } from "src/components/Tags/TagSelect";
import {
  BooleanSetting,
  NumberSetting,
  Setting,
  StringSetting,
} from "../Inputs";
import { SettingSection } from "../SettingSection";
import { useSettings } from "../context";
import { LoopGenerator } from "src/components/LoopRating/LoopGenerator";

// The fork's settings, stored in the UI config and read through
// src/core/forkConfig.ts: which group and tag its features use, and
// where hovering a scene card records a view.
export const ForkSettings: React.FC = () => {
  const { ui, saveUI } = useSettings();
  const { recordViews } = useForkConfig();

  return (
    <SettingSection
      headingID="config.ui.this_library.heading"
      subHeadingID="config.ui.this_library.description"
    >
      <Setting
        id="featured-group"
        className="fork-select-setting"
        headingID="config.ui.this_library.featured_group.heading"
        subHeadingID="config.ui.this_library.featured_group.description"
      >
        <GroupIDSelect
          isClearable
          ids={ui.featuredGroupId ? [ui.featuredGroupId] : []}
          onSelect={(items) => saveUI({ featuredGroupId: items[0]?.id ?? "" })}
        />
      </Setting>
      <Setting
        id="golden-tag"
        className="fork-select-setting"
        headingID="config.ui.this_library.golden_tag.heading"
        subHeadingID="config.ui.this_library.golden_tag.description"
      >
        <TagIDSelect
          isClearable
          ids={ui.goldenTagId ? [ui.goldenTagId] : []}
          onSelect={(items) => saveUI({ goldenTagId: items[0]?.id ?? "" })}
        />
      </Setting>
      <StringSetting
        id="loops-folder"
        headingID="config.ui.this_library.loops_folder.heading"
        subHeadingID="config.ui.this_library.loops_folder.description"
        value={ui.loopsFolder ?? ""}
        onChange={(v) => saveUI({ loopsFolder: v.trim() })}
      />
      <NumberSetting
        id="loops-batch-size"
        headingID="config.ui.this_library.loops_batch_size.heading"
        subHeadingID="config.ui.this_library.loops_batch_size.description"
        value={ui.loopsBatchSize ?? 8}
        onChange={(v) => saveUI({ loopsBatchSize: Math.max(1, v) })}
      />
      <NumberSetting
        id="loops-max-shows"
        headingID="config.ui.this_library.loops_max_shows.heading"
        subHeadingID="config.ui.this_library.loops_max_shows.description"
        value={ui.loopsMaxShows ?? 4}
        onChange={(v) => saveUI({ loopsMaxShows: Math.max(1, v) })}
      />
      <Setting
        id="loops-generator"
        headingID="config.ui.this_library.loops_generator.heading"
        subHeadingID="config.ui.this_library.loops_generator.description"
      >
        <LoopGenerator />
      </Setting>
      <BooleanSetting
        id="view-on-hover-landing"
        headingID="config.ui.this_library.view_on_hover.landing"
        subHeadingID="config.ui.this_library.view_on_hover.description"
        checked={ui.viewOnHoverLanding ?? true}
        disabled={!recordViews}
        onChange={(v) => saveUI({ viewOnHoverLanding: v })}
      />
      <BooleanSetting
        id="view-on-hover-scenes"
        headingID="config.ui.this_library.view_on_hover.scenes"
        subHeadingID="config.ui.this_library.view_on_hover.description"
        checked={ui.viewOnHoverScenes ?? false}
        disabled={!recordViews}
        onChange={(v) => saveUI({ viewOnHoverScenes: v })}
      />
    </SettingSection>
  );
};
