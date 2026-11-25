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

import { cn } from '@/lib/utils';
import { getAvatarColors } from '@/utils/avatar-color';
import * as AvatarPrimitive from '@radix-ui/react-avatar';
import { forwardRef, memo, useMemo } from 'react';
import { Avatar, AvatarFallback, AvatarImage } from './ui/avatar';

const getInitials = (name?: string) => {
  if (typeof name !== 'string' || !name) return '';
  const parts = name?.trim().split(/\s+/);
  if (parts.length === 1) {
    return parts[0][0].toUpperCase();
  }
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
};

export const RAGFlowAvatar = memo(
  forwardRef<
    React.ElementRef<typeof AvatarPrimitive.Root>,
    React.ComponentPropsWithoutRef<typeof AvatarPrimitive.Root> & {
      name?: string;
      avatar?: string;
      isPerson?: boolean;
    }
  >(({ name, avatar, isPerson = false, className, ...props }, ref) => {
    // Generate initial letter logic
    const { initials, from, to } = useMemo(
      () => ({
        initials: getInitials(name),
        from: 'hsl(0, 0%, 30%)',
        to: 'hsl(0, 0%, 80%)',
        ...(name ? getAvatarColors(name) : {}),
      }),
      [name],
    );

    return (
      <Avatar
        ref={ref}
        {...props}
        className={cn(className, { 'rounded-md': !isPerson })}
      >
        <AvatarImage src={avatar} />
        <AvatarFallback
          className="flex items-center justify-center bg-gradient-to-b text-white"
          style={{
            backgroundImage: `linear-gradient(to bottom, ${from}, ${to})`,
          }}
          role="presentation"
          aria-hidden="true"
        >
          <svg
            className="size-full block text-current select-none"
            viewBox={`${-(50 + 22.5 * (initials.length - 1))} -50 ${100 + 45 * (initials.length - 1)} 100`}
            preserveAspectRatio="xMinYMid meet"
          >
            <text
              fontSize={55}
              fill="currentColor"
              textAnchor="middle"
              dominantBaseline="central"
            >
              {initials}
            </text>
          </svg>
        </AvatarFallback>
      </Avatar>
    );
  }),
);

RAGFlowAvatar.displayName = 'RAGFlowAvatar';
