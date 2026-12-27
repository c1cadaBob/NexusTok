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
import type { TFunction } from 'i18next'

export function syncTopicLabel(t: TFunction, topic: string) {
  switch (topic) {
    case 'options':
      return t('System Settings')
    case 'channels':
      return t('Channels')
    case 'authz':
      return t('Admin Permissions')
    case 'plugins':
      return t('Task Plugins')
    case 'oauth_providers':
      return t('Custom OAuth Providers')
    case 'models':
      return t('Models')
    case 'subscription_plans':
      return t('Subscription Plans')
    default:
      return topic
  }
}
