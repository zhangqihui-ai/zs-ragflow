/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

import message from '@/components/ui/message';
import { Spin } from '@/components/ui/spin';
import request from '@/utils/request';
import { decodeBlobText } from '@/utils/file-util';
import classNames from 'classnames';
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { findTextSourceRange } from './text-source-locate';

// Business errors come back as HTTP 200 JSON bodies (e.g.
// {"code":102,"message":"document not found"}). Detect that shape and
// surface the message instead of painting raw JSON as file content.
const extractBusinessError = (text: string): string | null => {
  try {
    const parsed = JSON.parse(text) as {
      code?: unknown;
      message?: unknown;
    };
    if (
      parsed &&
      typeof parsed === 'object' &&
      typeof parsed.code === 'number' &&
      parsed.code !== 0 &&
      typeof parsed.message === 'string'
    ) {
      return parsed.message;
    }
  } catch {
    // Plain text document content.
  }
  return null;
};

type TxtPreviewerProps = {
  className?: string;
  url: string;
  selectedText?: string;
};
export const TxtPreviewer = ({
  className,
  url,
  selectedText,
}: TxtPreviewerProps) => {
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<string>('');
  const { t } = useTranslation();
  const viewport = useRef<HTMLDivElement>(null);
  const highlight = useRef<HTMLElement>(null);
  const selectedRange = useMemo(
    () => (selectedText ? findTextSourceRange(data, selectedText) : undefined),
    [data, selectedText],
  );

  useLayoutEffect(() => {
    const container = viewport.current;
    const selected = highlight.current;
    if (!selectedRange || !container || !selected) return;

    // Keep the surrounding page in place and leave some preceding text visible.
    container.scrollTop +=
      selected.getBoundingClientRect().top -
      container.getBoundingClientRect().top -
      container.clientHeight / 4;
  }, [loading, selectedRange]);

  useEffect(() => {
    setData('');
    setLoading(Boolean(url));
    if (!url) return;

    let current = true;
    const load = async () => {
      try {
        const res = await request(url, { method: 'GET', responseType: 'blob' });
        if (!current) return;
        const text = await decodeBlobText(res.data);
        if (!current) return;
        const businessError = extractBusinessError(text);
        if (businessError) {
          message.error(businessError);
        } else {
          setData(text);
        }
      } catch (err) {
        if (current) {
          message.error('Failed to load file');
          console.error('Error loading file:', err);
        }
      } finally {
        if (current) setLoading(false);
      }
    };
    void load();
    return () => {
      current = false;
    };
  }, [url]);
  return (
    <div
      ref={viewport}
      className={classNames(
        'relative w-full h-full p-4 overflow-auto bg-background-paper border border-border-normal rounded-md',
        className,
      )}
    >
      {loading && (
        <div className="absolute inset-0 flex items-center justify-center">
          <Spin />
        </div>
      )}

      {!loading && (
        <>
          {data && selectedText?.trim() && !selectedRange && (
            <p
              role="status"
              className="sticky top-0 bg-bg-base px-2 py-1 text-sm text-text-secondary"
            >
              {t('chunk.textSourceNotLocated')}
            </p>
          )}
          <pre className="whitespace-pre-wrap break-words p-2">
            {selectedRange ? (
              <>
                {data.slice(0, selectedRange.start)}
                <mark
                  ref={highlight}
                  className="rounded-[2px] bg-[color-mix(in_srgb,var(--dashboard-blue)_25%,transparent)] text-inherit"
                >
                  {data.slice(selectedRange.start, selectedRange.end)}
                </mark>
                {data.slice(selectedRange.end)}
              </>
            ) : (
              data
            )}
          </pre>
        </>
      )}
    </div>
  );
};
