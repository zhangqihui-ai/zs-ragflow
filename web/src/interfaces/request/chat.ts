export interface IFeedbackRequestBody {
  messageId?: string;
  thumbup?: boolean;
  feedback?: string;
}

export interface IAskRequestBody {
  question: string;
  kb_ids: string[];
  search_id?: string;
}

export interface IGenerateChatDescriptionRequest {
  name: string;
  dataset_ids: string[];
  language?: string;
}
